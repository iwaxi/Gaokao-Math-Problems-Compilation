package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

type region uint8

const (
	regionVisible region = iota
	regionMath
	regionSyntax
	regionComment
	regionCommandArgument
	regionPathURL
	regionVerbatim
)

type summary struct {
	scannedFiles                  int
	textHalfwidthParenOutsideMath int
	conditionParenNotIndependent  int
	unclassifiedParenthesis       int
	protectedMath                 int
	protectedSyntax               int
	protectedComment              int
	protectedCommandArgument      int
	protectedPathURL              int
	protectedVerbatim             int
	pendingFiles                  int
	pendingChanges                int
}

func (s *summary) add(other summary) {
	s.textHalfwidthParenOutsideMath += other.textHalfwidthParenOutsideMath
	s.conditionParenNotIndependent += other.conditionParenNotIndependent
	s.unclassifiedParenthesis += other.unclassifiedParenthesis
	s.protectedMath += other.protectedMath
	s.protectedSyntax += other.protectedSyntax
	s.protectedComment += other.protectedComment
	s.protectedCommandArgument += other.protectedCommandArgument
	s.protectedPathURL += other.protectedPathURL
	s.protectedVerbatim += other.protectedVerbatim
	s.pendingChanges += other.pendingChanges
}

type finding struct {
	Category string `json:"category"`
	Path     string `json:"path"`
	Line     int    `json:"line"`
	Column   int    `json:"column"`
	Excerpt  string `json:"excerpt"`
	Action   string `json:"action,omitempty"`
}

type edit struct {
	start       int
	end         int
	replacement string
	category    string
}

type sourceAnalysis struct {
	summary  summary
	findings []finding
	edits    []edit
}

type mathSpan struct {
	start       int
	end         int
	bodyStart   int
	bodyEnd     int
	open        string
	close       string
	display     bool
	conditionAt [2]int
}

type parenPair struct {
	open   int
	close  int
	nested bool
}

var (
	urlRe                 = regexp.MustCompile(`https?://[^\s{}]+|www\.[^\s{}]+`)
	pathRe                = regexp.MustCompile(`(?:[[:alnum:]_.-]+/)+[[:alnum:]_./()\-]+|[^\s{}]+\.(?:tex|pdf|png|jpe?g|svg)(?:[^\s{}]*)`)
	tupleBodyRe           = regexp.MustCompile(`^\s*[+-]?(?:\d+(?:\.\d+)?|[A-Za-z]|\\(?:infty|pi|e))\s*(?:,\s*[+-]?(?:\d+(?:\.\d+)?|[A-Za-z]|\\(?:infty|pi|e))\s*)+$`)
	equationTupleObjectRe = regexp.MustCompile(`^\s*[A-Za-z](?:_\{?[^=,\s]+\}?)?\s*=.+,\s*\\?\s*[A-Za-z](?:_\{?[^=,\s]+\}?)?\s*=.+$`)
	conditionRe           = regexp.MustCompile(`(?:[<>=]|\\(?:in|notin|leq?|geq?|ne|neq|subset(?:eq)?|supset(?:eq)?)(?:\b|\s|\{|\\))`)
)

func analyzeSource(path, src string) sourceAnalysis {
	regions, spans := classifySource(src)
	lines := lineStarts(src)
	analysis := sourceAnalysis{}

	conditionPositions := make(map[int]bool)
	for i := range spans {
		span := &spans[i]
		body := src[span.bodyStart:span.bodyEnd]
		open, close, mechanicallySafe, standalone := standaloneCondition(body)
		if standalone {
			absoluteOpen := span.bodyStart + open
			absoluteClose := span.bodyStart + close
			span.conditionAt = [2]int{absoluteOpen, absoluteClose}
			conditionPositions[absoluteOpen] = true
			conditionPositions[absoluteClose] = true
			analysis.summary.conditionParenNotIndependent++
			analysis.findings = append(analysis.findings, makeFinding(path, src, lines, absoluteOpen, "condition_paren_not_independent", "move_condition_parentheses_outside_math"))
			if mechanicallySafe && !span.display && (span.open == `\(` || span.open == `$`) {
				condition := strings.TrimSpace(src[absoluteOpen+1 : absoluteClose])
				if condition != "" {
					replacement := `（\(` + condition + `\)）`
					analysis.edits = append(analysis.edits, edit{start: span.start, end: span.end, replacement: replacement, category: "condition_paren_not_independent"})
				}
			}
			continue
		}

		open, close, ok := trailingCondition(body)
		if !ok {
			continue
		}
		absoluteOpen := span.bodyStart + open
		absoluteClose := span.bodyStart + close
		span.conditionAt = [2]int{absoluteOpen, absoluteClose}
		conditionPositions[absoluteOpen] = true
		conditionPositions[absoluteClose] = true
		analysis.summary.conditionParenNotIndependent++
		analysis.findings = append(analysis.findings, makeFinding(path, src, lines, absoluteOpen, "condition_paren_not_independent", "split_condition_annotation"))
		if !span.display && (span.open == `\(` || span.open == `$`) && !strings.Contains(src[absoluteOpen:absoluteClose+1], `\left`) && !strings.Contains(src[absoluteOpen:absoluteClose+1], `\right`) {
			mainBody := stripTrailingMathSpacing(src[span.bodyStart:absoluteOpen])
			condition := strings.TrimSpace(src[absoluteOpen+1 : absoluteClose])
			if mainBody != "" && condition != "" {
				replacement := span.open + mainBody + span.close + `（\(` + condition + `\)）`
				analysis.edits = append(analysis.edits, edit{start: span.start, end: span.end, replacement: replacement, category: "condition_paren_not_independent"})
			}
		}
	}

	for pos, b := range []byte(src) {
		if b != '(' && b != ')' {
			continue
		}
		switch regions[pos] {
		case regionVisible:
			analysis.summary.textHalfwidthParenOutsideMath++
		case regionMath:
			if !conditionPositions[pos] {
				analysis.summary.protectedMath++
			}
		case regionSyntax:
			analysis.summary.protectedSyntax++
		case regionComment:
			analysis.summary.protectedComment++
		case regionCommandArgument:
			analysis.summary.protectedCommandArgument++
		case regionPathURL:
			analysis.summary.protectedPathURL++
		case regionVerbatim:
			analysis.summary.protectedVerbatim++
		}
	}

	handledVisible := make(map[int]bool)
	for _, object := range findHalfOpenMathObjects(src, regions) {
		handledVisible[object.paren] = true
		whole := src[object.start:object.end]
		analysis.edits = append(analysis.edits, edit{start: object.start, end: object.end, replacement: `\(` + whole + `\)`, category: "math_object_boundary"})
		analysis.findings = append(analysis.findings, makeFinding(path, src, lines, object.paren, "text_halfwidth_paren_outside_math", "math_object_boundary"))
	}
	pairs, unmatched := visiblePairs(src, regions, handledVisible)
	for _, pos := range unmatched {
		analysis.summary.unclassifiedParenthesis++
		analysis.findings = append(analysis.findings, makeFinding(path, src, lines, pos, "unclassified_parenthesis", "manual_review"))
	}
	for _, pair := range pairs {
		category, replacement, ok := classifyVisiblePair(src, regions, pair)
		if !ok {
			analysis.summary.unclassifiedParenthesis += 2
			analysis.findings = append(analysis.findings, makeFinding(path, src, lines, pair.open, "unclassified_parenthesis", "manual_review"))
			continue
		}
		analysis.edits = append(analysis.edits, edit{start: pair.open, end: pair.close + 1, replacement: replacement, category: category})
		analysis.findings = append(analysis.findings, makeFinding(path, src, lines, pair.open, "text_halfwidth_paren_outside_math", category))
	}

	sort.Slice(analysis.edits, func(i, j int) bool { return analysis.edits[i].start < analysis.edits[j].start })
	analysis.summary.pendingChanges = len(analysis.edits)
	sort.SliceStable(analysis.findings, func(i, j int) bool {
		if analysis.findings[i].Path != analysis.findings[j].Path {
			return analysis.findings[i].Path < analysis.findings[j].Path
		}
		if analysis.findings[i].Line != analysis.findings[j].Line {
			return analysis.findings[i].Line < analysis.findings[j].Line
		}
		return analysis.findings[i].Column < analysis.findings[j].Column
	})
	return analysis
}

func classifySource(src string) ([]region, []mathSpan) {
	regions := make([]region, len(src))
	var spans []mathSpan
	for i := 0; i < len(src); {
		if regions[i] != regionVisible {
			i++
			continue
		}
		if strings.HasPrefix(src[i:], `%`) && !escapedAt(src, i) {
			end := strings.IndexByte(src[i:], '\n')
			if end < 0 {
				end = len(src) - i
			}
			markRegion(regions, i, i+end, regionComment)
			i += end
			continue
		}
		if strings.HasPrefix(src[i:], `\begin{verbatim}`) || strings.HasPrefix(src[i:], `\begin{Verbatim}`) {
			name := "verbatim"
			if strings.HasPrefix(src[i:], `\begin{Verbatim}`) {
				name = "Verbatim"
			}
			endToken := `\end{` + name + `}`
			endRel := strings.Index(src[i:], endToken)
			end := len(src)
			if endRel >= 0 {
				end = i + endRel + len(endToken)
			}
			markRegion(regions, i, end, regionVerbatim)
			i = end
			continue
		}
		if strings.HasPrefix(src[i:], `\verb`) {
			end := verbEnd(src, i)
			markRegion(regions, i, end, regionVerbatim)
			i = end
			continue
		}
		if span, ok := readMathSpan(src, i); ok {
			markRegion(regions, span.start, span.end, regionMath)
			markRegion(regions, span.start, span.bodyStart, regionSyntax)
			markRegion(regions, span.bodyEnd, span.end, regionSyntax)
			spans = append(spans, span)
			i = span.end
			continue
		}
		if end, customSpans, ok := readControlledDisplaySpans(src, i); ok {
			commandEnd, _ := commandEnd(src, i)
			markRegion(regions, i, commandEnd, regionSyntax)
			for _, span := range customSpans {
				markRegion(regions, span.bodyStart, span.bodyEnd, regionMath)
				if span.bodyStart > 0 {
					markRegion(regions, span.bodyStart-1, span.bodyStart, regionSyntax)
				}
				if span.bodyEnd < len(src) {
					markRegion(regions, span.bodyEnd, span.bodyEnd+1, regionSyntax)
				}
				spans = append(spans, span)
			}
			i = end
			continue
		}
		if src[i] == '\\' {
			end, name := commandEnd(src, i)
			markRegion(regions, i, end, regionSyntax)
			if isDefinitionCommand(name) {
				lineEnd := strings.IndexByte(src[end:], '\n')
				if lineEnd < 0 {
					lineEnd = len(src) - end
				}
				markRegion(regions, end, end+lineEnd, regionCommandArgument)
				i = end + lineEnd
				continue
			}
			i = classifyCommandArguments(src, regions, end, name)
			continue
		}
		i++
	}
	markPatternRegions(src, regions, urlRe, regionPathURL)
	markPatternRegions(src, regions, pathRe, regionPathURL)
	return regions, spans
}

func readControlledDisplaySpans(src string, start int) (int, []mathSpan, bool) {
	if start >= len(src) || src[start] != '\\' {
		return start, nil, false
	}
	commandEndPos, name := commandEnd(src, start)
	argCount := 0
	switch name {
	case "examdisplaymath", "examdisplayaligned", "examdisplaychain":
		argCount = 1
	case "examdisplaycases":
		argCount = 2
	case "examdisplayarray":
		argCount = 4
	default:
		return start, nil, false
	}
	i := skipSpaces(src, commandEndPos)
	for i < len(src) && src[i] == '[' {
		i = skipSpaces(src, balancedEnd(src, i, '[', ']'))
	}
	spans := make([]mathSpan, 0, argCount)
	for arg := 0; arg < argCount; arg++ {
		if i >= len(src) || src[i] != '{' {
			return start, nil, false
		}
		end := balancedEnd(src, i, '{', '}')
		if end <= i || end > len(src) || src[end-1] != '}' {
			return start, nil, false
		}
		spans = append(spans, mathSpan{start: i + 1, end: end - 1, bodyStart: i + 1, bodyEnd: end - 1, display: true})
		i = skipSpaces(src, end)
	}
	return i, spans, true
}

func readMathSpan(src string, start int) (mathSpan, bool) {
	type delimiter struct {
		open, close string
		display     bool
	}
	for _, d := range []delimiter{{`\(`, `\)`, false}, {`\[`, `\]`, true}, {`$$`, `$$`, true}, {`$`, `$`, false}} {
		if !strings.HasPrefix(src[start:], d.open) || escapedAt(src, start) && d.open[0] == '$' {
			continue
		}
		bodyStart := start + len(d.open)
		endRel := findUnescaped(src[bodyStart:], d.close)
		if endRel < 0 {
			return mathSpan{}, false
		}
		bodyEnd := bodyStart + endRel
		return mathSpan{start: start, end: bodyEnd + len(d.close), bodyStart: bodyStart, bodyEnd: bodyEnd, open: d.open, close: d.close, display: d.display}, true
	}
	if !strings.HasPrefix(src[start:], `\begin{`) {
		return mathSpan{}, false
	}
	nameStart := start + len(`\begin{`)
	nameEndRel := strings.IndexByte(src[nameStart:], '}')
	if nameEndRel < 0 {
		return mathSpan{}, false
	}
	nameEnd := nameStart + nameEndRel
	name := src[nameStart:nameEnd]
	if !mathEnvironment(name) {
		return mathSpan{}, false
	}
	openEnd := nameEnd + 1
	close := `\end{` + name + `}`
	endRel := strings.Index(src[openEnd:], close)
	if endRel < 0 {
		return mathSpan{}, false
	}
	bodyEnd := openEnd + endRel
	return mathSpan{start: start, end: bodyEnd + len(close), bodyStart: openEnd, bodyEnd: bodyEnd, open: src[start:openEnd], close: close, display: true}, true
}

func mathEnvironment(name string) bool {
	name = strings.TrimSuffix(name, "*")
	switch name {
	case "math", "displaymath", "equation", "align", "aligned", "gather", "multline", "split", "cases", "array", "matrix", "pmatrix", "bmatrix", "vmatrix", "Vmatrix", "examdisplaycases":
		return true
	default:
		return false
	}
}

func classifyCommandArguments(src string, regions []region, start int, name string) int {
	i := skipSpaces(src, start)
	if i < len(src) && src[i] == '*' {
		markRegion(regions, i, i+1, regionSyntax)
		i = skipSpaces(src, i+1)
	}
	for i < len(src) && src[i] == '[' {
		end := balancedEnd(src, i, '[', ']')
		if name != "item" {
			markRegion(regions, i, end, regionCommandArgument)
		}
		i = skipSpaces(src, end)
	}
	protect := nonVisibleMandatoryArgs(name)
	for arg := 0; arg < protect && i < len(src) && src[i] == '{'; arg++ {
		end := balancedEnd(src, i, '{', '}')
		markRegion(regions, i, end, regionCommandArgument)
		i = skipSpaces(src, end)
	}
	return i
}

func nonVisibleMandatoryArgs(name string) int {
	switch name {
	case "href":
		return 1
	case "multicolumn", "multirow":
		return 2
	case "parbox", "raisebox":
		return 1
	case "begin", "end", "bitmapfigure", "bitmapinlinefigure", "bitmapinclude", "choicebitmap", "texfigure", "texinclude", "choicetexfigure", "sourcefigure", "includegraphics", "input", "include", "label", "ref", "eqref", "pageref", "cite", "url", "path", "graphicspath", "bibliography", "documentclass", "usepackage", "setlength", "addtolength":
		return 1
	default:
		return 0
	}
}

func isDefinitionCommand(name string) bool {
	return name == "def" || name == "gdef" || name == "edef" || name == "xdef" || strings.HasPrefix(name, "newcommand") || strings.HasPrefix(name, "renewcommand") || strings.HasPrefix(name, "Declare")
}

type halfOpenMathObject struct {
	start int
	end   int
	paren int
}

func findHalfOpenMathObjects(src string, regions []region) []halfOpenMathObject {
	var objects []halfOpenMathObject
	for i := 0; i < len(src); i++ {
		if regions[i] != regionVisible {
			continue
		}
		var close byte
		switch src[i] {
		case '[':
			close = ')'
		case '(':
			close = ']'
		default:
			continue
		}
		lineEnd := strings.IndexByte(src[i:], '\n')
		if lineEnd < 0 {
			lineEnd = len(src) - i
		}
		endRel := strings.IndexByte(src[i+1:i+lineEnd], close)
		if endRel < 0 {
			continue
		}
		end := i + 1 + endRel
		if !tupleBodyRe.MatchString(src[i+1:end]) || !safeMathObjectRegion(regions, i, end+1) {
			continue
		}
		paren := end
		if src[i] == '(' {
			paren = i
		}
		objects = append(objects, halfOpenMathObject{start: i, end: end + 1, paren: paren})
		i = end
	}
	return objects
}

func safeMathObjectRegion(regions []region, start, end int) bool {
	for i := start; i < end; i++ {
		switch regions[i] {
		case regionVisible, regionSyntax:
		default:
			return false
		}
	}
	return true
}

func visiblePairs(src string, regions []region, handled map[int]bool) ([]parenPair, []int) {
	var pairs []parenPair
	var unmatched []int
	var stack []int
	lineStart := 0
	for i := 0; i <= len(src); i++ {
		if i == len(src) || src[i] == '\n' {
			unmatched = append(unmatched, stack...)
			stack = stack[:0]
			lineStart = i + 1
			continue
		}
		if regions[i] != regionVisible {
			continue
		}
		if handled[i] {
			continue
		}
		switch src[i] {
		case '(':
			stack = append(stack, i)
		case ')':
			if len(stack) == 0 {
				unmatched = append(unmatched, i)
				continue
			}
			open := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			pairs = append(pairs, parenPair{open: open, close: i, nested: len(stack) > 0 || containsVisibleParen(src, regions, open+1, i)})
		}
		_ = lineStart
	}
	return pairs, unmatched
}

func containsVisibleParen(src string, regions []region, start, end int) bool {
	for i := start; i < end; i++ {
		if regions[i] == regionVisible && (src[i] == '(' || src[i] == ')') {
			return true
		}
	}
	return false
}

func classifyVisiblePair(src string, regions []region, pair parenPair) (string, string, bool) {
	if pair.nested {
		return "", "", false
	}
	inner := src[pair.open+1 : pair.close]
	whole := src[pair.open : pair.close+1]
	if containsVisibleHan(src, regions, pair.open+1, pair.close) {
		return "text_parentheses_fullwidth", "（" + inner + "）", true
	}
	if isOneInlineMathSpan(inner) {
		return "independent_condition_outer_parentheses", "（" + inner + "）", true
	}
	if conditionRe.MatchString(inner) {
		trimmed := strings.TrimSpace(inner)
		if trimmed != "" {
			return "independent_condition_math_boundary", `（\(` + trimmed + `\)）`, true
		}
	}
	if tupleBodyRe.MatchString(inner) {
		return "math_object_boundary", `\(` + whole + `\)`, true
	}
	return "", "", false
}

func standaloneCondition(body string) (int, int, bool, bool) {
	start := 0
	for start < len(body) {
		r, size := utf8.DecodeRuneInString(body[start:])
		if !unicode.IsSpace(r) {
			break
		}
		start += size
	}
	end := len(body)
	for end > start {
		r, size := utf8.DecodeLastRuneInString(body[:end])
		if !unicode.IsSpace(r) {
			break
		}
		end -= size
	}
	if end-start < 3 || body[start] != '(' || body[end-1] != ')' {
		return 0, 0, false, false
	}
	depth := 0
	for i := start; i < end; i++ {
		switch body[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 && i != end-1 {
				return 0, 0, false, false
			}
			if depth < 0 {
				return 0, 0, false, false
			}
		}
	}
	if depth != 0 {
		return 0, 0, false, false
	}
	inner := strings.TrimSpace(body[start+1 : end-1])
	if inner == "" || equationTupleObjectRe.MatchString(inner) || !conditionRe.MatchString(inner) {
		return 0, 0, false, false
	}
	_, _, _, nestedStandalone := standaloneCondition(inner)
	return start, end - 1, !nestedStandalone, true
}

func trailingCondition(body string) (int, int, bool) {
	end := len(strings.TrimRightFunc(body, unicode.IsSpace))
	if end == 0 || body[end-1] != ')' {
		return 0, 0, false
	}
	depth := 0
	open := -1
	for i := end - 1; i >= 0; i-- {
		switch body[i] {
		case ')':
			depth++
		case '(':
			depth--
			if depth == 0 {
				open = i
				i = -1
			}
		}
	}
	if open <= 0 {
		return 0, 0, false
	}
	inner := body[open+1 : end-1]
	if !conditionRe.MatchString(inner) {
		return 0, 0, false
	}
	prefix := body[:open]
	separatorPrefix := prefix
	if strings.HasSuffix(separatorPrefix, `\left`) {
		separatorPrefix = strings.TrimSuffix(separatorPrefix, `\left`)
	}
	if separatorPrefix == "" || !hasConditionSeparator(separatorPrefix) || stripTrailingMathSpacing(separatorPrefix) == "" {
		return 0, 0, false
	}
	return open, end - 1, true
}

func hasConditionSeparator(prefix string) bool {
	if prefix == "" {
		return false
	}
	last, _ := utf8.DecodeLastRuneInString(prefix)
	if unicode.IsSpace(last) {
		return true
	}
	for _, suffix := range []string{`\quad`, `\qquad`, `\,`, `\;`, `\:`, `\enspace`} {
		if strings.HasSuffix(prefix, suffix) {
			return true
		}
	}
	return false
}

func stripTrailingMathSpacing(s string) string {
	s = strings.TrimSpace(s)
	for {
		old := s
		for _, suffix := range []string{`\quad`, `\qquad`, `\,`, `\;`, `\:`, `\enspace`} {
			if strings.HasSuffix(s, suffix) {
				s = strings.TrimSpace(strings.TrimSuffix(s, suffix))
			}
		}
		if s == old {
			return s
		}
	}
}

func applyEdits(src string, edits []edit) (string, error) {
	if len(edits) == 0 {
		return src, nil
	}
	ordered := append([]edit(nil), edits...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].start < ordered[j].start })
	last := 0
	var out strings.Builder
	for _, change := range ordered {
		if change.start < last || change.start < 0 || change.end < change.start || change.end > len(src) {
			return "", fmt.Errorf("overlapping or invalid %s edit at [%d,%d)", change.category, change.start, change.end)
		}
		out.WriteString(src[last:change.start])
		out.WriteString(change.replacement)
		last = change.end
	}
	out.WriteString(src[last:])
	return out.String(), nil
}

func makeFinding(path, src string, starts []int, pos int, category, action string) finding {
	line, column := sourcePosition(src, starts, pos)
	lineStart := starts[line-1]
	lineEnd := strings.IndexByte(src[lineStart:], '\n')
	if lineEnd < 0 {
		lineEnd = len(src) - lineStart
	}
	excerpt := strings.Join(strings.Fields(src[lineStart:lineStart+lineEnd]), " ")
	if len([]rune(excerpt)) > 220 {
		excerpt = string([]rune(excerpt)[:220]) + "..."
	}
	return finding{Category: category, Path: path, Line: line, Column: column, Excerpt: excerpt, Action: action}
}

func lineStarts(src string) []int {
	starts := []int{0}
	for i := range src {
		if src[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

func sourcePosition(src string, starts []int, pos int) (int, int) {
	index := sort.Search(len(starts), func(i int) bool { return starts[i] > pos }) - 1
	if index < 0 {
		index = 0
	}
	return index + 1, utf8.RuneCountInString(src[starts[index]:pos]) + 1
}

func containsVisibleHan(src string, regions []region, start, end int) bool {
	for i := start; i < end; {
		r, size := utf8.DecodeRuneInString(src[i:end])
		if regions[i] == regionVisible && unicode.Is(unicode.Han, r) {
			return true
		}
		i += size
	}
	return false
}

func isOneInlineMathSpan(s string) bool {
	trimmed := strings.TrimSpace(s)
	if strings.HasPrefix(trimmed, `\(`) && strings.HasSuffix(trimmed, `\)`) {
		inner := trimmed[2 : len(trimmed)-2]
		return !strings.Contains(inner, `\)`)
	}
	if strings.HasPrefix(trimmed, `$`) && strings.HasSuffix(trimmed, `$`) && len(trimmed) >= 2 && !strings.HasPrefix(trimmed, `$$`) {
		return !strings.Contains(trimmed[1:len(trimmed)-1], `$`)
	}
	return false
}

func commandEnd(src string, start int) (int, string) {
	i := start + 1
	if i >= len(src) {
		return i, ""
	}
	if !isASCIIAlpha(src[i]) && src[i] != '@' {
		return i + 1, src[i : i+1]
	}
	begin := i
	for i < len(src) && (isASCIIAlpha(src[i]) || src[i] == '@') {
		i++
	}
	return i, src[begin:i]
}

func balancedEnd(src string, start int, open, close byte) int {
	depth := 0
	for i := start; i < len(src); i++ {
		if src[i] == open && !escapedAt(src, i) {
			depth++
		}
		if src[i] == close && !escapedAt(src, i) {
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return len(src)
}

func markPatternRegions(src string, regions []region, re *regexp.Regexp, kind region) {
	for _, match := range re.FindAllStringIndex(src, -1) {
		allowed := true
		for i := match[0]; i < match[1]; i++ {
			if regions[i] != regionVisible {
				allowed = false
				break
			}
		}
		if allowed {
			markRegion(regions, match[0], match[1], kind)
		}
	}
}

func markRegion(regions []region, start, end int, kind region) {
	if start < 0 {
		start = 0
	}
	if end > len(regions) {
		end = len(regions)
	}
	for i := start; i < end; i++ {
		regions[i] = kind
	}
}

func verbEnd(src string, start int) int {
	i := start + len(`\verb`)
	if i < len(src) && src[i] == '*' {
		i++
	}
	if i >= len(src) || src[i] == '\n' {
		return i
	}
	delim := src[i]
	if end := strings.IndexByte(src[i+1:], delim); end >= 0 {
		return i + 1 + end + 1
	}
	return len(src)
}

func findUnescaped(s, token string) int {
	start := 0
	for {
		pos := strings.Index(s[start:], token)
		if pos < 0 {
			return -1
		}
		absolute := start + pos
		if !escapedAt(s, absolute) || strings.HasPrefix(token, `\`) {
			return absolute
		}
		start = absolute + len(token)
	}
}

func escapedAt(s string, pos int) bool {
	count := 0
	for i := pos - 1; i >= 0 && s[i] == '\\'; i-- {
		count++
	}
	return count%2 == 1
}

func skipSpaces(src string, i int) int {
	for i < len(src) && (src[i] == ' ' || src[i] == '\t' || src[i] == '\n' || src[i] == '\r') {
		i++
	}
	return i
}

func isASCIIAlpha(b byte) bool {
	return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z'
}
