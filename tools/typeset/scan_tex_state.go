package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type zone int

const (
	zoneOther zone = iota
	zoneStem
	zoneChoices
	zoneAnswer
	zoneSolution
)

type mathMode int

const (
	mathNone mathMode = iota
	mathInlineParen
	mathDisplayBracket
	mathDollar
	mathDoubleDollar
	mathEnv
)

type hit struct {
	category string
	zone     string
	path     string
	line     int
	text     string
}

type hitJSON struct {
	Category string `json:"category"`
	Zone     string `json:"zone"`
	Path     string `json:"path"`
	Line     int    `json:"line"`
	Text     string `json:"text"`
}

type problemFigureState struct {
	sawText        bool
	leadingFigures []hit
	pendingFigures []hit
}

type fillblankProblemState struct {
	active  bool
	start   int
	hasFill bool
	text    strings.Builder
}

type solutionFigureBodyState struct {
	depth int
}

var arrayEnvironmentRe = regexp.MustCompile(`\\(?:begin|end)\{array\}`)
var structuredRelationRe = regexp.MustCompile(`(?:=|<|>|\\(?:le|ge|neq|ne|in|notin|subset|supset))`)
var forbiddenFigureHeightRe = regexp.MustCompile(`(?:^|[,\[])\s*(?:height|max\s+(?:total)?height)\s*=`)
var hiddenAutomaticFigureCaptionRe = regexp.MustCompile(`\\captionsetup(?:\s*\[\s*figure\s*\])?\s*\{[^}]*\b(?:label|text)format\s*=\s*empty\b`)

func main() {
	root := flag.String("root", "content", "TeX content root to scan")
	maxPerCategory := flag.Int("max", 80, "maximum hits to print per category")
	jsonl := flag.Bool("jsonl", false, "print machine-readable JSONL hits")
	flag.Parse()

	files, err := collectTexFiles(*root)
	if err != nil {
		exitErr(err)
	}

	var hits []hit
	for _, file := range files {
		if err := scanFile(file, &hits); err != nil {
			exitErr(err)
		}
	}

	if *jsonl {
		out, err := formatHitsJSONL(hits)
		if err != nil {
			exitErr(err)
		}
		fmt.Print(out)
		return
	}

	fmt.Printf("scanned_files=%d\n", len(files))
	counts := map[string]int{}
	for _, h := range hits {
		counts[h.category]++
	}

	categories := make([]string, 0, len(counts))
	for category := range counts {
		categories = append(categories, category)
	}
	sort.Strings(categories)

	for _, category := range categories {
		total := counts[category]
		fmt.Printf("## %s: %d\n", category, total)
		shown := 0
		for _, h := range hits {
			if h.category != category || shown >= *maxPerCategory {
				continue
			}
			fmt.Printf("%s:%d: %s\n", h.path, h.line, truncate(h.text, 260))
			shown++
		}
		if total > shown {
			fmt.Printf("... %d more\n", total-shown)
		}
	}
}

func collectTexFiles(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if filepath.Ext(path) == ".tex" {
			files = append(files, path)
		}
		return nil
	})
	sort.Strings(files)
	return files, err
}

func scanFile(path string, hits *[]hit) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	scanStructuredMathLayout(path, string(data), hits)
	scanHiddenAutomaticFigureCaptions(path, string(data), hits)

	lines := strings.Split(string(data), "\n")
	current := zoneOther
	latinMode := mathNone
	textMode := mathNone
	customDisplayDepth := 0
	problemFigures := problemFigureState{}
	currentSection := ""
	fillblankProblem := fillblankProblemState{}
	solutionFigureBody := solutionFigureBodyState{}
	solutionPrevBlank := true
	figureGroupDepth := 0
	for i, line := range lines {
		lineNo := i + 1
		trimmed := strings.TrimSpace(line)
		inCustomDisplay := customDisplayDepth > 0 || containsExamDisplayCommand(line)

		if strings.HasPrefix(trimmed, `\chapter`) || strings.HasPrefix(trimmed, `\section`) {
			current = zoneOther
			latinMode = mathNone
			textMode = mathNone
			problemFigures = problemFigureState{}
			fillblankProblem = fillblankProblemState{}
			solutionPrevBlank = true
			currentSection = ""
			if strings.HasPrefix(trimmed, `\section`) {
				if name, ok := sectionName(trimmed); ok {
					currentSection = name
				}
			}
		}

		if containsOldTrigSymbol(line) {
			addHit(hits, "old_trig_symbol", path, lineNo, trimmed)
		}
		if isOldProblemCommandLine(trimmed) {
			addHit(hits, "old_problem_command", path, lineNo, trimmed)
		}
		if strings.HasPrefix(trimmed, `\section{`) && strings.HasPrefix(path, "content/root/") {
			if name, ok := sectionName(trimmed); ok && !allowedSection(name) {
				addHit(hits, "nonstandard_root_section", path, lineNo, trimmed)
			}
		}
		if strings.HasPrefix(trimmed, `\section{`) {
			if name, ok := sectionName(trimmed); ok && isSpecialProblemSection(name) && !allowedSection(name) {
				addHit(hits, "numbered_special_section", path, lineNo, trimmed)
			}
		}
		if containsExamOrganizationLine(trimmed) {
			addHit(hits, "exam_organization_line", path, lineNo, trimmed)
		}
		if strings.HasPrefix(trimmed, `\begin{optionlist}`) || strings.HasPrefix(trimmed, `\end{optionlist}`) {
			addHit(hits, "optionlist_environment", path, lineNo, trimmed)
		}
		if strings.HasPrefix(trimmed, `\begin{romanlist}`) || strings.HasPrefix(trimmed, `\end{romanlist}`) {
			addHit(hits, "romanlist_environment", path, lineNo, trimmed)
		}
		if isInlineTexDrawingEnvironmentLine(trimmed) {
			addHit(hits, "inline_tex_drawing_environment", path, lineNo, trimmed)
		}
		if containsOptionalItemLabel(line) {
			addHit(hits, "optional_item_label", path, lineNo, trimmed)
		}
		if containsManualEnumerateItemLabel(line) {
			addHit(hits, "manual_enumerate_item_label", path, lineNo, trimmed)
		}
		scanFigureMacroUsage(path, lineNo, line, hits, &figureGroupDepth)
		scanSolutionFigureUsage(path, lineNo, line, hits, &solutionFigureBody)
		if containsInvalidTemperatureUnit(line) {
			addHit(hits, "invalid_temperature_unit", path, lineNo, trimmed)
		}
		if containsDoubledEnvironmentCommand(line) {
			addHit(hits, "doubled_environment_command", path, lineNo, trimmed)
		}
		if optionHit := scanOptionLetterUsage(path, lineNo, line); optionHit != nil {
			*hits = append(*hits, *optionHit)
		}

		if containsExamSourceNote(line) {
			addHit(hits, "exam_source_note", path, lineNo, trimmed)
		}
		if containsScoreNote(line) {
			addHit(hits, "score_note", path, lineNo, trimmed)
		}
		if containsManualPageBreak(trimmed) {
			addHit(hits, "manual_pagebreak", path, lineNo, trimmed)
		}
		if containsBadFillBlank(line) {
			addHit(hits, "bad_fill_blank", path, lineNo, trimmed)
		}
		if containsFillBlankMisuse(line) {
			addHit(hits, "fillinblank_misuse", path, lineNo, trimmed)
		}
		if containsFillBlankSpacing(line) {
			addHit(hits, "fillinblank_spacing", path, lineNo, trimmed)
		}
		if inCustomDisplay {
			customDisplayDepth = updateExamDisplayDepth(line, customDisplayDepth)
			continue
		}

		inspect := line
		if pos := strings.Index(line, `\begin{problem}`); pos >= 0 {
			current = zoneStem
			inspect = line[pos+len(`\begin{problem}`):]
			problemFigures = problemFigureState{}
			fillblankProblem = startFillblankProblem(currentSection, lineNo)
		}
		if pos := indexCommand(line, `\problem`); pos >= 0 {
			current = zoneStem
			inspect = line[pos+len(`\problem`):]
			problemFigures = problemFigureState{}
			fillblankProblem = startFillblankProblem(currentSection, lineNo)
		}

		if current == zoneStem {
			stemPart, nextZone := splitStemLine(inspect)
			updateFillblankProblem(&fillblankProblem, stemPart)
			checkProblemFigurePlacement(path, lineNo, stemPart, hits, &problemFigures)
			if isStandaloneCircledSubquestionLine(stemPart) {
				addHit(hits, "standalone_circled_subquestion", path, lineNo, stemPart)
			}
			scanStem(path, lineNo, stemPart, line, hits, &latinMode, &textMode)
			if nextZone != nil {
				if *nextZone == zoneOther {
					finishFillblankProblem(path, hits, &fillblankProblem)
				}
				if *nextZone != zoneStem && *nextZone != zoneSolution {
					latinMode = mathNone
					textMode = mathNone
				}
				current = *nextZone
				if current == zoneOther {
					problemFigures = problemFigureState{}
				}
			}
			continue
		}

		if current == zoneChoices {
			scanChoice(path, lineNo, line, hits, &textMode)
			_, nextZone := splitStructuralLine(line)
			if nextZone != nil {
				if *nextZone != zoneStem && *nextZone != zoneSolution {
					latinMode = mathNone
					textMode = mathNone
				}
				current = *nextZone
			}
			continue
		}

		if strings.Contains(line, `\answer{`) {
			current = zoneAnswer
			latinMode = mathNone
			textMode = mathNone
			problemFigures = problemFigureState{}
			scanAnswer(path, lineNo, line, hits)
		}
		if strings.Contains(line, `\begin{answer}`) {
			current = zoneAnswer
			latinMode = mathNone
			textMode = mathNone
			problemFigures = problemFigureState{}
			scanAnswer(path, lineNo, line, hits)
		}
		if strings.Contains(line, `\solution{`) {
			current = zoneSolution
			textMode = mathNone
			problemFigures = problemFigureState{}
			solutionPrevBlank = true
		}
		if strings.Contains(line, `\begin{solution}`) {
			current = zoneSolution
			textMode = mathNone
			problemFigures = problemFigureState{}
			solutionPrevBlank = true
		}
		if current == zoneSolution {
			if !solutionPrevBlank && startsSolutionSubquestionParagraph(line) {
				addHit(hits, "solution_subquestion_missing_paragraph", path, lineNo, line)
			}
			if containsInlineSolutionSubquestionMissingParagraph(line) {
				addHit(hits, "solution_subquestion_missing_paragraph", path, lineNo, line)
			}
			scanSolution(path, lineNo, line, hits, &latinMode, &textMode)
			solutionPrevBlank = isSolutionParagraphBoundaryLine(line)
		}
	}
	return nil
}

func scanStructuredMathLayout(path string, input string, hits *[]hit) {
	for _, loc := range arrayEnvironmentRe.FindAllStringIndex(input, -1) {
		line, text := sourceLineAt(input, loc[0])
		addHit(hits, "array_environment", path, line, text)
	}

	const begin = `\begin{cases}`
	const end = `\end{cases}`
	offset := 0
	for {
		startRel := strings.Index(input[offset:], begin)
		if startRel < 0 {
			break
		}
		start := offset + startRel
		bodyStart := start + len(begin)
		stopRel := strings.Index(input[bodyStart:], end)
		if stopRel < 0 {
			break
		}
		stop := bodyStart + stopRel
		body := input[bodyStart:stop]
		if !strings.Contains(body, `\\`) && flatCasesBodyNeedsRows(body) {
			line, text := sourceLineAt(input, start)
			addHit(hits, "cases_missing_row_break", path, line, text)
		} else if strings.Contains(body, `\\`) && casesRowsShareSourceLine(body) {
			line, text := sourceLineAt(input, start)
			addHit(hits, "cases_rows_same_source_line", path, line, text)
		}
		offset = stop + len(end)
	}
}

func casesRowsShareSourceLine(body string) bool {
	firstNewline := strings.IndexByte(body, '\n')
	if firstNewline < 0 {
		return true
	}
	if strings.TrimSpace(body[:firstNewline]) != "" {
		return true
	}
	lastNewline := strings.LastIndexByte(body, '\n')
	if strings.TrimSpace(body[lastNewline+1:]) != "" {
		return true
	}
	for _, line := range strings.Split(body, "\n") {
		ends := topLevelCaseSeparatorEnds(line)
		if len(ends) > 1 {
			return true
		}
		if len(ends) == 1 && strings.TrimSpace(line[ends[0]:]) != "" {
			return true
		}
	}
	return false
}

func topLevelCaseSeparatorEnds(line string) []int {
	var ends []int
	depth := 0
	for i := 0; i+1 < len(line); i++ {
		switch line[i] {
		case '{':
			if i == 0 || line[i-1] != '\\' {
				depth++
			}
		case '}':
			if i == 0 || line[i-1] != '\\' {
				if depth > 0 {
					depth--
				}
			}
		case '\\':
			if depth != 0 || line[i+1] != '\\' {
				continue
			}
			stop := i + 2
			if stop < len(line) && line[stop] == '[' {
				if closeRel := strings.IndexByte(line[stop:], ']'); closeRel >= 0 {
					stop += closeRel + 1
				}
			}
			ends = append(ends, stop)
			i = stop - 1
		}
	}
	return ends
}

func flatCasesBodyNeedsRows(body string) bool {
	parts := splitStructuredTopLevelCommas(strings.TrimSpace(body))
	if len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	if len(parts) < 2 {
		return false
	}
	allRelations := true
	for _, part := range parts {
		if !structuredRelationRe.MatchString(part) {
			allRelations = false
			break
		}
	}
	if allRelations {
		return true
	}
	if len(parts)%2 != 0 {
		return false
	}
	for i := 0; i < len(parts); i += 2 {
		if structuredRelationRe.MatchString(parts[i]) || !structuredRelationRe.MatchString(parts[i+1]) {
			return false
		}
	}
	return true
}

func splitStructuredTopLevelCommas(input string) []string {
	var parts []string
	start := 0
	depth := 0
	for i := 0; i < len(input); i++ {
		switch input[i] {
		case '{':
			if i == 0 || input[i-1] != '\\' {
				depth++
			}
		case '}':
			if i == 0 || input[i-1] != '\\' {
				if depth > 0 {
					depth--
				}
			}
		case ',':
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(input[start:i]))
				start = i + 1
			}
		}
	}
	parts = append(parts, strings.TrimSpace(input[start:]))
	return parts
}

func sourceLineAt(input string, offset int) (int, string) {
	line := strings.Count(input[:offset], "\n") + 1
	start := strings.LastIndex(input[:offset], "\n") + 1
	stopRel := strings.IndexByte(input[offset:], '\n')
	stop := len(input)
	if stopRel >= 0 {
		stop = offset + stopRel
	}
	return line, strings.TrimSpace(input[start:stop])
}

func startFillblankProblem(section string, lineNo int) fillblankProblemState {
	return fillblankProblemState{
		active: section == "填空题",
		start:  lineNo,
	}
}

func updateFillblankProblem(state *fillblankProblemState, stemPart string) {
	if !state.active {
		return
	}
	if strings.Contains(stemPart, `\fillinblank{}`) {
		state.hasFill = true
	}
	if strings.TrimSpace(stemPart) != "" {
		state.text.WriteString(stemPart)
		state.text.WriteByte('\n')
	}
}

func finishFillblankProblem(path string, hits *[]hit, state *fillblankProblemState) {
	if !state.active {
		return
	}
	text := strings.TrimSpace(state.text.String())
	if text != "" && !state.hasFill && !strings.Contains(text, `\choices`) {
		addHit(hits, "missing_fillinblank_in_fillblank_section", path, state.start, text)
	}
	*state = fillblankProblemState{}
}

func checkProblemFigurePlacement(path string, lineNo int, stemPart string, hits *[]hit, state *problemFigureState) {
	trimmed := strings.TrimSpace(stripLineComment(stemPart))
	if trimmed == "" {
		return
	}
	if startsWithFigureCommand(trimmed) {
		if !state.sawText {
			state.leadingFigures = append(state.leadingFigures, hit{
				category: "figure_before_problem_text",
				zone:     "problem",
				path:     path,
				line:     lineNo,
				text:     trimmed,
			})
		}
		state.pendingFigures = append(state.pendingFigures, hit{
			category: "condition_figure_before_subquestions",
			zone:     "problem",
			path:     path,
			line:     lineNo,
			text:     trimmed,
		})
		return
	}
	if strings.Contains(trimmed, `\begin{enumerate}`) && len(state.pendingFigures) > 0 {
		for _, pending := range state.pendingFigures {
			*hits = append(*hits, pending)
		}
		state.pendingFigures = nil
	}
	if !isStructuralOnlyStemLine(trimmed) {
		if !state.sawText && len(state.leadingFigures) > 0 {
			for _, pending := range state.leadingFigures {
				*hits = append(*hits, pending)
			}
			state.leadingFigures = nil
		}
		state.pendingFigures = nil
		state.sawText = true
	}
}

func startsWithFigureCommand(line string) bool {
	for _, prefix := range []string{
		`\bitmapfigure`,
		`\includegraphics`,
		`\begin{center}\bitmapfigure`,
		`\begin{center}\includegraphics`,
		`\begin{figure}`,
	} {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

var optionLetterMathRe = regexp.MustCompile(`(?:选项|故选项|故选|答案(?:为)?)[[:space:]]*\\\(([A-E])\\\)`)
var optionLetterTextMathRe = regexp.MustCompile(`(?:选项|故选项|故选|答案(?:为)?)[^\\n]{0,12}\\(?:mathrm|text)\{([A-E])\}`)

func scanOptionLetterUsage(path string, lineNo int, line string) *hit {
	plain := stripLineComment(line)
	if optionLetterMathRe.MatchString(plain) {
		return &hit{category: "option_letter_in_math", zone: "answer", path: path, line: lineNo, text: strings.TrimSpace(plain)}
	}
	// Only flag \mathrm{A}/\text{A} when the same clause explicitly denotes a
	// selected option; standalone mathematical letters remain valid variables.
	if optionLetterTextMathRe.MatchString(plain) {
		return &hit{category: "option_letter_redundant_math", zone: "answer", path: path, line: lineNo, text: strings.TrimSpace(plain)}
	}
	return nil
}

func containsInvalidTemperatureUnit(line string) bool {
	return strings.Contains(stripLineComment(line), `\circC`)
}

func containsDoubledEnvironmentCommand(line string) bool {
	plain := stripLineComment(line)
	for _, env := range []string{"problem", "answer", "solution"} {
		for _, command := range []string{`\\begin{` + env + `}`, `\\end{` + env + `}`} {
			for start := 0; ; {
				rel := strings.Index(plain[start:], command)
				if rel < 0 {
					break
				}
				idx := start + rel
				if idx == 0 || plain[idx-1] != '\\' {
					return true
				}
				start = idx + len(command)
			}
		}
	}
	return false
}

func braceDeltaForFigureGroup(line string) int {
	start := strings.Index(line, `\examfiguregroup`)
	if start < 0 {
		return 0
	}
	delta := 0
	for i := start + len(`\examfiguregroup`); i < len(line); i++ {
		if line[i] == '%' && !isEscaped(line, i) {
			break
		}
		switch line[i] {
		case '{':
			delta++
		case '}':
			delta--
		}
	}
	if delta < 0 {
		return 0
	}
	return delta
}

func scanFigureMacroUsage(path string, lineNo int, line string, hits *[]hit, groupDepth *int) {
	trimmed := strings.TrimSpace(stripLineComment(line))
	inGroup := *groupDepth > 0
	if forbiddenFigureHeightRe.MatchString(trimmed) {
		addHit(hits, "forbidden_figure_height_limit", path, lineNo, trimmed)
	}
	if hasExtraLowLevelFigureCloser(trimmed) {
		addHit(hits, "extra_low_level_figure_closer", path, lineNo, trimmed)
	}
	if strings.Contains(trimmed, `\examfiguregroup`) {
		inGroup = true
		*groupDepth += braceDeltaForFigureGroup(trimmed)
	}
	if !inGroup && strings.Contains(trimmed, `\bitmapinclude`) {
		addHit(hits, "low_level_figure_macro", path, lineNo, trimmed)
	}
	if !inGroup && strings.Contains(trimmed, `\texinclude`) {
		addHit(hits, "low_level_figure_macro", path, lineNo, trimmed)
	}
	if strings.Contains(trimmed, `\includegraphics`) && !strings.Contains(trimmed, `\choicebitmap`) {
		addHit(hits, "raw_includegraphics", path, lineNo, trimmed)
	}
	if strings.Contains(trimmed, `\begin{figure}`) || strings.Contains(trimmed, `\end{figure}`) {
		addHit(hits, "raw_figure_environment", path, lineNo, trimmed)
	}
	if strings.Contains(trimmed, `\captionof`) || strings.Contains(trimmed, `\bitmapinsertcaption`) {
		addHit(hits, "manual_figure_caption", path, lineNo, trimmed)
	}
	if *groupDepth > 0 && !strings.Contains(trimmed, `\examfiguregroup`) {
		for _, r := range trimmed {
			if r == '{' {
				*groupDepth++
			} else if r == '}' && *groupDepth > 0 {
				*groupDepth--
			}
		}
	}
}

func scanHiddenAutomaticFigureCaptions(path string, input string, hits *[]hit) {
	lines := strings.Split(input, "\n")
	for i, line := range lines {
		lines[i] = stripLineComment(line)
	}
	plain := strings.Join(lines, "\n")
	for _, match := range hiddenAutomaticFigureCaptionRe.FindAllStringIndex(plain, -1) {
		lineNo := strings.Count(plain[:match[0]], "\n") + 1
		addHit(
			hits,
			"hidden_automatic_figure_caption",
			path,
			lineNo,
			plain[match[0]:match[1]],
		)
	}
}

// hasExtraLowLevelFigureCloser recognizes a bare low-level figure call whose
// final argument is correctly closed, followed by exactly one stray `}`.  It
// is intentionally anchored at the start of the trimmed line so a legal
// marker such as \solutionfigure{\bitmapfigure{...}} is not reported.
func hasExtraLowLevelFigureCloser(line string) bool {
	commands := map[string]int{
		`\bitmapfigure`:    1,
		`\texfigure`:       1,
		`\sourcefigure`:    1,
		`\examfiguregroup`: 2,
	}
	for command, argCount := range commands {
		if !strings.HasPrefix(line, command) {
			continue
		}
		rest := strings.TrimSpace(line[len(command):])
		if strings.HasPrefix(rest, "[") {
			end := matchingDelimiter(rest, 0, '[', ']')
			if end < 0 {
				return false
			}
			rest = strings.TrimSpace(rest[end+1:])
		}
		for i := 0; i < argCount; i++ {
			if len(rest) == 0 || rest[0] != '{' {
				return false
			}
			end := matchingDelimiter(rest, 0, '{', '}')
			if end < 0 {
				return false
			}
			rest = strings.TrimSpace(rest[end+1:])
		}
		return rest == "}"
	}
	return false
}

// scanSolutionFigureUsage validates the explicit marker contract without
// attempting to parse arbitrary TeX.  Figure calls in answer/solution bodies
// are required to be standalone \solutionfigure{\bitmapfigure...} or
// \solutionfigure{\texfigure...} lines; inline/source figures remain inline.
func scanSolutionFigureUsage(path string, lineNo int, line string, hits *[]hit, state *solutionFigureBodyState) {
	plain := strings.TrimSpace(stripLineComment(line))
	beginCount := strings.Count(plain, `\begin{answer}`) + strings.Count(plain, `\begin{solution}`)
	endCount := strings.Count(plain, `\end{answer}`) + strings.Count(plain, `\end{solution}`)
	inside := state.depth > 0 || beginCount > 0
	directBody := strings.Contains(plain, `\answer{`) || strings.Contains(plain, `\solution{`)
	if strings.Contains(plain, `\solutionfigure`) {
		if !inside && !directBody {
			addHit(hits, "solution_figure_marker_outside_body", path, lineNo, plain)
		} else {
			markerCount := strings.Count(plain, `\solutionfigure`)
			switch {
			case markerCount > 1:
				addHit(hits, "solution_figure_marker_nested", path, lineNo, plain)
			default:
				payload, ok := parseSolutionFigureMarker(plain)
				if !ok || !isAllowedSolutionFigure(payload) {
					addHit(hits, "solution_figure_marker_malformed", path, lineNo, plain)
				}
			}
		}
	} else if inside {
		if hasFloatingSolutionFigure(plain) {
			addHit(hits, "solution_figure_naked", path, lineNo, plain)
		}
	}
	state.depth += beginCount - endCount
	if state.depth < 0 {
		state.depth = 0
	}
}

func hasFloatingSolutionFigure(line string) bool {
	if strings.Contains(line, `\bitmapfigure`) || strings.Contains(line, `\texfigure`) {
		return true
	}
	return strings.Contains(line, `\sourcefigure`) && !strings.Contains(line, `float=inline`)
}

func parseSolutionFigureMarker(line string) (string, bool) {
	const command = `\solutionfigure`
	if !strings.HasPrefix(line, command) {
		return "", false
	}
	rest := strings.TrimSpace(line[len(command):])
	if len(rest) == 0 || rest[0] != '{' {
		return "", false
	}
	end := matchingDelimiter(rest, 0, '{', '}')
	if end < 0 || strings.TrimSpace(rest[end+1:]) != "" {
		return "", false
	}
	return rest[1:end], true
}

func isAllowedSolutionFigure(payload string) bool {
	payload = strings.TrimSpace(payload)
	if strings.Contains(payload, `\solutionfigure`) || strings.Contains(payload, `float=inline`) {
		return false
	}
	for _, command := range []string{`\bitmapfigure`, `\texfigure`} {
		if !strings.HasPrefix(payload, command) {
			continue
		}
		rest := strings.TrimSpace(payload[len(command):])
		if len(rest) > 0 && rest[0] == '[' {
			end := matchingDelimiter(rest, 0, '[', ']')
			if end < 0 {
				return false
			}
			rest = strings.TrimSpace(rest[end+1:])
		}
		if len(rest) == 0 || rest[0] != '{' {
			return false
		}
		end := matchingDelimiter(rest, 0, '{', '}')
		return end >= 0 && strings.TrimSpace(rest[end+1:]) == ""
	}
	return false
}

func matchingDelimiter(input string, start int, open, close byte) int {
	if start < 0 || start >= len(input) || input[start] != open {
		return -1
	}
	depth := 0
	for i := start; i < len(input); i++ {
		if input[i] == '%' && !isEscaped(input, i) {
			break
		}
		switch input[i] {
		case open:
			depth++
		case close:
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func isStructuralOnlyStemLine(line string) bool {
	switch {
	case strings.HasPrefix(line, `\begin{enumerate}`),
		strings.HasPrefix(line, `\end{enumerate}`),
		strings.HasPrefix(line, `\begin{circlelist}`),
		strings.HasPrefix(line, `\end{circlelist}`):
		return true
	case strings.HasPrefix(line, `\item`):
		return strings.TrimSpace(strings.TrimPrefix(line, `\item`)) == ""
	default:
		return false
	}
}

func stripLineComment(line string) string {
	for i, r := range line {
		if r == '%' && !isEscaped(line, i) {
			return line[:i]
		}
	}
	return line
}

var examDisplayCommands = []string{
	`\examdisplaymath`,
	`\examdisplayaligned`,
	`\examdisplaycases`,
	`\examdisplayarray`,
	`\examdisplaychain`,
}

func containsExamDisplayCommand(line string) bool {
	return indexExamDisplayCommand(line) >= 0
}

func indexExamDisplayCommand(line string) int {
	best := -1
	for _, command := range examDisplayCommands {
		pos := strings.Index(line, command)
		if pos >= 0 && (best < 0 || pos < best) {
			best = pos
		}
	}
	return best
}

func updateExamDisplayDepth(line string, current int) int {
	start := 0
	if current == 0 {
		start = indexExamDisplayCommand(line)
		if start < 0 {
			return 0
		}
	}
	depth := current
	for i := start; i < len(line); i++ {
		if line[i] == '%' && !isEscaped(line, i) {
			break
		}
		switch line[i] {
		case '{':
			if !isEscaped(line, i) {
				depth++
			}
		case '}':
			if !isEscaped(line, i) && depth > 0 {
				depth--
			}
		}
	}
	return depth
}

func splitStemLine(line string) (string, *zone) {
	cutAt := len(line)
	var next *zone
	for _, candidate := range []struct {
		needle string
		next   zone
	}{
		{`\begin{answer}`, zoneAnswer},
		{`\answer{`, zoneAnswer},
		{`\begin{solution}`, zoneSolution},
		{`\solution{`, zoneSolution},
		{`\choices`, zoneChoices},
		{`\end{problem}`, zoneOther},
		{`\begin{problem}`, zoneStem},
		{`\problem`, zoneStem},
		{`\section`, zoneOther},
		{`\chapter`, zoneOther},
	} {
		pos := strings.Index(line, candidate.needle)
		if candidate.needle == `\problem` {
			pos = indexCommand(line, candidate.needle)
		}
		if pos >= 0 && pos < cutAt {
			cutAt = pos
			z := candidate.next
			next = &z
		}
	}
	return line[:cutAt], next
}

func splitStructuralLine(line string) (string, *zone) {
	cutAt := len(line)
	var next *zone
	for _, candidate := range []struct {
		needle string
		next   zone
	}{
		{`\begin{answer}`, zoneAnswer},
		{`\answer{`, zoneAnswer},
		{`\begin{solution}`, zoneSolution},
		{`\solution{`, zoneSolution},
		{`\end{problem}`, zoneOther},
		{`\begin{problem}`, zoneStem},
		{`\problem`, zoneStem},
		{`\section`, zoneOther},
		{`\chapter`, zoneOther},
	} {
		pos := strings.Index(line, candidate.needle)
		if candidate.needle == `\problem` {
			pos = indexCommand(line, candidate.needle)
		}
		if pos >= 0 && pos < cutAt {
			cutAt = pos
			z := candidate.next
			next = &z
		}
	}
	return line[:cutAt], next
}

func scanStem(path string, lineNo int, stem string, fullLine string, hits *[]hit, mode *mathMode, textMode *mathMode) {
	if *mode != mathNone || *textMode != mathNone {
		advanceMathMode(stem, mode)
		advanceMathMode(stem, textMode)
		return
	}
	layoutLine := isLayoutCommandLine(stem)
	if containsDisplayMath(stem) {
		addHit(hits, "stem_display_math", path, lineNo, fullLine)
	}
	plain := stripInlineMath(stem)
	if !layoutLine && containsTextCommaOutsideMath(stem, textMode) {
		addHit(hits, "text_halfwidth_comma", path, lineNo, fullLine)
	}
	if !layoutLine && containsTextHalfwidthPunctOutsideMath(stem, textMode) {
		addHit(hits, "text_halfwidth_punct", path, lineNo, fullLine)
	}
	if !layoutLine && containsTextHalfwidthQuestionOutsideMath(stem, textMode) {
		addHit(hits, "text_halfwidth_question", path, lineNo, fullLine)
	}
	if !layoutLine && containsTextHalfwidthExclamationOutsideMath(stem, textMode) {
		addHit(hits, "text_halfwidth_exclamation", path, lineNo, fullLine)
	}
	if !layoutLine && containsChineseFullStopOutsideMath(stem, textMode) {
		addHit(hits, "chinese_full_stop", path, lineNo, fullLine)
	}
	if !layoutLine && containsTextWrappedNumericInterval(stem) {
		addHit(hits, "text_wrapped_numeric_interval", path, lineNo, fullLine)
	}
	if !layoutLine && containsTextBareNumericIntervalList(stem, textMode) {
		addHit(hits, "text_bare_interval_list", path, lineNo, fullLine)
	}
	if containsQuadrantFillLayout(stem) {
		addHit(hits, "quadrant_fill_layout", path, lineNo, fullLine)
	}
	if !layoutLine && containsBareNegativeNumberOutsideMath(stem, textMode) {
		addHit(hits, "bare_negative_number", path, lineNo, fullLine)
	}
	if *mode != mathNone || *textMode != mathNone {
		return
	}
	if containsBadSubnumDun(plain) {
		addHit(hits, "bad_subnum_dun", path, lineNo, fullLine)
	}
	if containsBadSubnumASCII(plain) {
		addHit(hits, "bad_subnum_ascii", path, lineNo, fullLine)
	}
	if containsBadSubnumFullwidth(plain) {
		addHit(hits, "bad_subnum_fullwidth", path, lineNo, fullLine)
	}
	if containsSolutionMarker(stem) {
		addHit(hits, "solution_marker_in_stem", path, lineNo, fullLine)
	}
	if containsInlineChoiceOption(stem) {
		addHit(hits, "inline_choice_option", path, lineNo, fullLine)
	}
	if containsOptionalBracketLabel(stem) {
		addHit(hits, "optional_bracket_label", path, lineNo, fullLine)
	}
	if containsInlineLimWithoutDisplaystyle(stem) {
		addHit(hits, "inline_lim_without_displaystyle", path, lineNo, fullLine)
	}
	if containsInlineSubquestionList(stem) {
		addHit(hits, "inline_subquestion_list", path, lineNo, fullLine)
	}
	if containsInlineConditionList(stem) {
		addHit(hits, "inline_condition_list", path, lineNo, fullLine)
	}
	if containsUnitFillBlankLayout(stem) {
		addHit(hits, "unit_fillblank_layout", path, lineNo, fullLine)
	}
	if !layoutLine && containsNumberUnitWithoutSpace(stem) {
		addHit(hits, "number_unit_without_space", path, lineNo, fullLine)
	}
	if !layoutLine && containsBareUnitText(plain) {
		addHit(hits, "bare_unit_text", path, lineNo, fullLine)
	}

	if strings.Contains(plain, "前 n 项") || strings.Contains(plain, "前n项") {
		addHit(hits, "naked_n_front_terms", path, lineNo, fullLine)
	}
	if strings.Contains(plain, "自然数 n") || strings.Contains(plain, "正整数 n") {
		addHit(hits, "naked_n_integer_text", path, lineNo, fullLine)
	}
	if strings.Contains(plain, "温度 T 是时间 t") || strings.Contains(plain, "T 是时间 t") {
		addHit(hits, "naked_time_T_t", path, lineNo, fullLine)
	}
	if containsNakedAxis(plain) {
		addHit(hits, "naked_axis", path, lineNo, fullLine)
	}
	if containsThenVarEq(plain) {
		addHit(hits, "naked_then_var_eq", path, lineNo, fullLine)
	}
	if layoutLine {
		advanceMathMode(stem, mode)
		advanceMathMode(stem, textMode)
	} else {
		scanNakedLatinMath(path, lineNo, stem, fullLine, hits, mode)
	}
}

func scanAnswer(path string, lineNo int, line string, hits *[]hit) {
	if strings.Contains(line, `\solution{`) || containsSolutionMarker(line) {
		addHit(hits, "answer_solution_mixed", path, lineNo, line)
	}
	if containsNumberUnitWithoutSpace(line) {
		addHit(hits, "number_unit_without_space_answer", path, lineNo, line)
	}
	if containsTextWrappedNumericInterval(line) {
		addHit(hits, "text_wrapped_numeric_interval_answer", path, lineNo, line)
	}
	mode := mathNone
	if containsTextBareNumericIntervalList(line, &mode) {
		addHit(hits, "text_bare_interval_list_answer", path, lineNo, line)
	}
	mode = mathNone
	if containsChineseFullStopOutsideMath(line, &mode) {
		addHit(hits, "chinese_full_stop_answer", path, lineNo, line)
	}
	mode = mathNone
	if containsBareNegativeNumberOutsideMath(line, &mode) {
		addHit(hits, "bare_negative_number_answer", path, lineNo, line)
	}
}

func scanChoice(path string, lineNo int, line string, hits *[]hit, textMode *mathMode) {
	if *textMode != mathNone {
		advanceMathMode(line, textMode)
		return
	}
	layoutLine := isLayoutCommandLine(line)
	if !layoutLine && containsTextCommaOutsideMath(line, textMode) {
		addHit(hits, "text_halfwidth_comma_choice", path, lineNo, line)
	}
	if !layoutLine && containsTextHalfwidthPunctOutsideMath(line, textMode) {
		addHit(hits, "text_halfwidth_punct_choice", path, lineNo, line)
	}
	if !layoutLine && containsTextHalfwidthQuestionOutsideMath(line, textMode) {
		addHit(hits, "text_halfwidth_question_choice", path, lineNo, line)
	}
	if !layoutLine && containsTextHalfwidthExclamationOutsideMath(line, textMode) {
		addHit(hits, "text_halfwidth_exclamation_choice", path, lineNo, line)
	}
	if !layoutLine && containsChineseFullStopOutsideMath(line, textMode) {
		addHit(hits, "chinese_full_stop_choice", path, lineNo, line)
	}
	if !layoutLine && containsTextWrappedNumericInterval(line) {
		addHit(hits, "text_wrapped_numeric_interval_choice", path, lineNo, line)
	}
	if !layoutLine && containsTextBareNumericIntervalList(line, textMode) {
		addHit(hits, "text_bare_interval_list_choice", path, lineNo, line)
	}
	if !layoutLine && containsBareNegativeNumberOutsideMath(line, textMode) {
		addHit(hits, "bare_negative_number_choice", path, lineNo, line)
	}
	if !layoutLine && containsNumberUnitWithoutSpace(line) {
		addHit(hits, "number_unit_without_space_choice", path, lineNo, line)
	}
	if layoutLine {
		advanceMathMode(line, textMode)
	}
}

func scanSolution(path string, lineNo int, line string, hits *[]hit, mode *mathMode, textMode *mathMode) {
	if *mode != mathNone || *textMode != mathNone {
		advanceMathMode(line, mode)
		advanceMathMode(line, textMode)
		return
	}
	if containsSolutionMarker(line) {
		addHit(hits, "solution_marker_in_solution", path, lineNo, line)
	}
	plain := stripInlineMath(line)
	layoutLine := isLayoutCommandLine(line)
	if !layoutLine && containsTextCommaOutsideMath(line, textMode) {
		addHit(hits, "text_halfwidth_comma_solution", path, lineNo, line)
	}
	if !layoutLine && containsTextHalfwidthPunctOutsideMath(line, textMode) {
		addHit(hits, "text_halfwidth_punct_solution", path, lineNo, line)
	}
	if !layoutLine && containsTextHalfwidthQuestionOutsideMath(line, textMode) {
		addHit(hits, "text_halfwidth_question_solution", path, lineNo, line)
	}
	if !layoutLine && containsTextHalfwidthExclamationOutsideMath(line, textMode) {
		addHit(hits, "text_halfwidth_exclamation_solution", path, lineNo, line)
	}
	if !layoutLine && containsChineseFullStopOutsideMath(line, textMode) {
		addHit(hits, "chinese_full_stop_solution", path, lineNo, line)
	}
	if !layoutLine && containsTextWrappedNumericInterval(line) {
		addHit(hits, "text_wrapped_numeric_interval_solution", path, lineNo, line)
	}
	if !layoutLine && containsTextBareNumericIntervalList(line, textMode) {
		addHit(hits, "text_bare_interval_list_solution", path, lineNo, line)
	}
	if containsQuadrantFillLayout(line) {
		addHit(hits, "quadrant_fill_layout_solution", path, lineNo, line)
	}
	if !layoutLine && containsBareNegativeNumberOutsideMath(line, textMode) {
		addHit(hits, "bare_negative_number_solution", path, lineNo, line)
	}
	if *mode != mathNone || *textMode != mathNone {
		return
	}
	if containsUnitFillBlankLayout(line) {
		addHit(hits, "unit_fillblank_layout_solution", path, lineNo, line)
	}
	if !layoutLine && containsNumberUnitWithoutSpace(line) {
		addHit(hits, "number_unit_without_space_solution", path, lineNo, line)
	}
	if !layoutLine && containsBareUnitText(plain) {
		addHit(hits, "bare_unit_text_solution", path, lineNo, line)
	}
	if layoutLine {
		advanceMathMode(line, mode)
		advanceMathMode(line, textMode)
	} else {
		scanNakedLatinMath(path, lineNo, line, line, hits, mode)
	}
}

var solutionSubquestionLineRe = regexp.MustCompile(`^(?:\\qquad|\\quad|[ \t　])*(?:（[2-9][0-9]*）|\([2-9][0-9]*\)|[2-9][0-9]*[）)])\S`)
var inlineSolutionSubquestionRe = regexp.MustCompile(`(?:^|[^0-9])[。.;；!?？！][ \t　]*(?:（[2-9][0-9]*）|\([2-9][0-9]*\)|[2-9][0-9]*[）)])\S`)

func startsSolutionSubquestionParagraph(line string) bool {
	head, _ := splitAtComment(line)
	return solutionSubquestionLineRe.MatchString(strings.TrimSpace(head))
}

func containsInlineSolutionSubquestionMissingParagraph(line string) bool {
	head, _ := splitAtComment(line)
	plain := stripInlineMath(head)
	return inlineSolutionSubquestionRe.MatchString(plain)
}

func isSolutionParagraphBoundaryLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	return trimmed == "" ||
		strings.HasPrefix(trimmed, `\begin{solution}`) ||
		strings.HasPrefix(trimmed, `\solution{`) ||
		strings.HasPrefix(trimmed, `\end{solution}`)
}

func advanceMathMode(line string, mode *mathMode) {
	scanLineOutsideMath(line, mode, func(token string, prior string, after string) {})
}

var quadrantFillScanPatterns = []*regexp.Regexp{
	regexp.MustCompile(`第[ \t　]*(?:几[ \t　]*)?象限[ \t　]*\\fillinblank\{\}`),
	regexp.MustCompile(`第[ \t　]+\\fillinblank\{\}[ \t　]*象限|第[ \t　]*\\fillinblank\{\}[ \t　]+象限`),
}

func containsQuadrantFillLayout(line string) bool {
	head, _ := splitAtComment(line)
	for _, pattern := range quadrantFillScanPatterns {
		if pattern.MatchString(head) {
			return true
		}
	}
	return false
}

func containsTextCommaOutsideMath(line string, mode *mathMode) bool {
	if isLayoutCommandLine(line) {
		return false
	}
	found := false
	scanTextSegmentsOutsideMath(line, mode, func(segment string, prior string) {
		if found {
			return
		}
		if textSegmentHasHalfwidthComma(segment, prior) {
			found = true
		}
	})
	return found
}

func containsTextHalfwidthPunctOutsideMath(line string, mode *mathMode) bool {
	if isLayoutCommandLine(line) {
		return false
	}
	found := false
	scanTextSegmentsOutsideMath(line, mode, func(segment string, prior string) {
		if found {
			return
		}
		if textSegmentHasHalfwidthPunct(segment, prior) {
			found = true
		}
	})
	return found
}

func containsTextHalfwidthQuestionOutsideMath(line string, mode *mathMode) bool {
	if isLayoutCommandLine(line) {
		return false
	}
	found := false
	scanTextSegmentsOutsideMath(line, mode, func(segment string, prior string) {
		if !found && textSegmentHasHalfwidthQuestion(segment, prior) {
			found = true
		}
	})
	return found
}

func containsTextHalfwidthExclamationOutsideMath(line string, mode *mathMode) bool {
	if isLayoutCommandLine(line) {
		return false
	}
	found := false
	scanTextSegmentsOutsideMath(line, mode, func(segment string, prior string) {
		if !found && textSegmentHasHalfwidthExclamation(segment, prior) {
			found = true
		}
	})
	return found
}

func containsChineseFullStopOutsideMath(line string, mode *mathMode) bool {
	if isLayoutCommandLine(line) {
		return false
	}
	advanceMathMode(line, mode)
	return textSegmentHasChineseFullStop(stripLineComment(line))
}

func containsBareNegativeNumberOutsideMath(line string, mode *mathMode) bool {
	found := false
	scanTextSegmentsOutsideMath(line, mode, func(segment string, prior string) {
		if found {
			return
		}
		if textSegmentHasBareNegativeNumber(segment, prior) {
			found = true
		}
	})
	return found
}

func scanTextSegmentsOutsideMath(line string, mode *mathMode, onSegment func(segment string, prior string)) {
	var out strings.Builder
	for i := 0; i < len(line); {
		if *mode != mathNone {
			next, ok := findMathEnd(line[i:], *mode)
			if !ok {
				return
			}
			out.WriteString(line[i : i+next])
			i += next
			*mode = mathNone
			continue
		}

		nextMath, nextMode, openingLen := findMathStart(line[i:])
		if nextMath == 0 {
			if openingLen <= 0 {
				return
			}
			out.WriteString(line[i : i+openingLen])
			i += openingLen
			*mode = nextMode
			continue
		}
		if nextMath > 0 {
			segment := line[i : i+nextMath]
			onSegment(segment, out.String())
			out.WriteString(segment)
			i += nextMath
			continue
		}

		onSegment(line[i:], out.String())
		return
	}
}

func textSegmentHasHalfwidthComma(segment string, prior string) bool {
	var out strings.Builder
	for i := 0; i < len(segment); {
		if segment[i] == '%' && !isEscaped(segment, i) {
			return false
		}
		if segment[i] == '\\' {
			size := texCommandSize(segment[i:])
			out.WriteString(segment[i : i+size])
			i += size
			continue
		}
		if segment[i] == ',' && shouldReportTextComma(prior+out.String(), segment[i+1:]) {
			return true
		}
		r, size := utf8.DecodeRuneInString(segment[i:])
		out.WriteRune(r)
		i += size
	}
	return false
}

func textSegmentHasHalfwidthPunct(segment string, prior string) bool {
	var out strings.Builder
	for i := 0; i < len(segment); {
		if segment[i] == '%' && !isEscaped(segment, i) {
			return false
		}
		if segment[i] == '\\' {
			size := texCommandSize(segment[i:])
			out.WriteString(segment[i : i+size])
			i += size
			continue
		}
		r, size := utf8.DecodeRuneInString(segment[i:])
		if r == ':' && isASCIIDigitRune(beforeNonSpace(prior+out.String())) && startsWithASCIIDigit(segment[i+size:]) {
			out.WriteRune(r)
			i += size
			continue
		}
		if isHalfwidthTextPunct(r) && shouldReportTextHalfwidthPunct(prior+out.String(), segment[i+size:]) {
			return true
		}
		out.WriteRune(r)
		i += size
	}
	return false
}

func textSegmentHasHalfwidthQuestion(segment string, prior string) bool {
	return textSegmentHasHalfwidthMark(segment, prior, '?')
}

func textSegmentHasHalfwidthExclamation(segment string, prior string) bool {
	return textSegmentHasHalfwidthMark(segment, prior, '!')
}

func textSegmentHasHalfwidthMark(segment string, prior string, mark byte) bool {
	var out strings.Builder
	for i := 0; i < len(segment); {
		if segment[i] == '%' && !isEscaped(segment, i) {
			return false
		}
		if segment[i] == '\\' {
			size := texCommandSize(segment[i:])
			out.WriteString(segment[i : i+size])
			i += size
			continue
		}
		if segment[i] == mark && shouldReportTextHalfwidthMark(prior+out.String(), segment[i+1:], mark) {
			return true
		}
		r, size := utf8.DecodeRuneInString(segment[i:])
		out.WriteRune(r)
		i += size
	}
	return false
}

func shouldReportTextHalfwidthMark(prior string, after string, mark byte) bool {
	trimmedPrior := strings.TrimRightFunc(prior, unicode.IsSpace)
	trimmedAfter := strings.TrimLeftFunc(after, unicode.IsSpace)
	if specialHalfwidthMarkPlaceholder(prior, after) {
		return false
	}
	if trimmedAfter == "" {
		last := lastRuneOrZero(trimmedPrior)
		return strings.HasSuffix(trimmedPrior, `\)`) || unicode.In(last, unicode.Han) || isCJKPunctuation(last)
	}
	prev := beforeNonSpace(prior)
	next := firstNonSpace(after)
	if prev == 0 || next == 0 || prev == '\\' || next == '\\' {
		return false
	}
	if unicode.In(prev, unicode.Han) || unicode.In(next, unicode.Han) || isCJKPunctuation(prev) || isCJKPunctuation(next) {
		return true
	}
	_ = mark
	return false
}

func specialHalfwidthMarkPlaceholder(prior string, after string) bool {
	return strings.HasSuffix(strings.TrimRightFunc(prior, unicode.IsSpace), "“") &&
		strings.HasPrefix(strings.TrimLeftFunc(after, unicode.IsSpace), "”")
}

func textSegmentHasBareNegativeNumber(segment string, prior string) bool {
	var out strings.Builder
	for i := 0; i < len(segment); {
		if segment[i] == '%' && !isEscaped(segment, i) {
			return false
		}
		if segment[i] == '\\' {
			size := texCommandSize(segment[i:])
			out.WriteString(segment[i : i+size])
			i += size
			continue
		}
		_, size, ok := readBareNegativeNumber(segment[i:])
		if ok && canReportBareNegativeNumber(prior+out.String(), segment[i+size:]) {
			return true
		}
		r, size := utf8.DecodeRuneInString(segment[i:])
		out.WriteRune(r)
		i += size
	}
	return false
}

func textSegmentHasChineseFullStop(segment string) bool {
	for i := 0; i < len(segment); {
		if segment[i] == '%' && !isEscaped(segment, i) {
			return false
		}
		if segment[i] == '\\' {
			size := texCommandSize(segment[i:])
			i += size
			continue
		}
		r, size := utf8.DecodeRuneInString(segment[i:])
		if r == '。' {
			return true
		}
		i += size
	}
	return false
}

func readBareNegativeNumber(s string) (string, int, bool) {
	if len(s) < 2 || s[0] != '-' || !isASCIIDigit(s[1]) {
		return "", 0, false
	}
	i := 2
	for i < len(s) && isASCIIDigit(s[i]) {
		i++
	}
	if i < len(s) && s[i] == '.' && i+1 < len(s) && isASCIIDigit(s[i+1]) {
		i += 2
		for i < len(s) && isASCIIDigit(s[i]) {
			i++
		}
	}
	return s[:i], i, true
}

func canReportBareNegativeNumber(prior string, after string) bool {
	prev := beforeNonSpace(prior)
	if isASCIIWordRune(prev) || unicode.IsDigit(prev) || prev == '_' || prev == '/' || prev == '\\' {
		return false
	}
	if prev == '-' || prev == '+' || prev == '=' || prev == '<' || prev == '>' {
		return false
	}
	next := firstNonSpace(after)
	if isASCIIWordRune(next) || next == '_' || next == '/' {
		return false
	}
	return true
}

func shouldReportTextComma(prior string, after string) bool {
	trimmedPrior := strings.TrimRightFunc(prior, unicode.IsSpace)
	trimmedAfter := strings.TrimLeftFunc(after, unicode.IsSpace)
	if trimmedAfter == "" {
		last := lastRuneOrZero(trimmedPrior)
		return strings.HasSuffix(trimmedPrior, `\)`) || containsHan(string(last)) || isCJKPunctuation(last)
	}
	prev := beforeNonSpace(prior)
	next := firstNonSpace(after)
	if prev == 0 || next == 0 {
		return false
	}
	if unicode.IsDigit(prev) && unicode.IsDigit(next) {
		return false
	}
	if isASCIIWordRune(prev) && isASCIIWordRune(next) {
		return false
	}
	if strings.HasSuffix(trimmedPrior, `\)`) || strings.HasPrefix(trimmedAfter, `\(`) {
		return true
	}
	if prev == '\\' || next == '\\' {
		return false
	}
	return isChineseTextCommaContext(prev, next) || containsHan(lastRunes(prior, 10)) || containsHan(firstRunes(after, 10))
}

func isHalfwidthTextPunct(r rune) bool {
	switch r {
	case ';', ':', '(', ')':
		return true
	default:
		return false
	}
}

func shouldReportTextHalfwidthPunct(prior string, after string) bool {
	prev := beforeNonSpace(prior)
	next := firstNonSpace(after)
	if prev == '\\' || next == '\\' {
		return false
	}
	if prev == 0 || next == 0 {
		return false
	}
	if containsHan(lastRunes(prior, 12)) || containsHan(firstRunes(after, 12)) {
		return true
	}
	return isCJKPunctuation(prev) || isCJKPunctuation(next)
}

func lastRuneOrZero(s string) rune {
	if s == "" {
		return 0
	}
	r, _ := utf8.DecodeLastRuneInString(s)
	return r
}

func splitAtComment(s string) (string, string) {
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && !isEscaped(s, i) {
			return s[:i], s[i:]
		}
	}
	return s, ""
}

func isChineseTextCommaContext(prev rune, next rune) bool {
	return containsHan(string(prev)) || containsHan(string(next)) || isCJKPunctuation(prev) || isCJKPunctuation(next)
}

func containsHan(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Han) {
			return true
		}
	}
	return false
}

func isCJKPunctuation(r rune) bool {
	switch r {
	case '，', '。', '；', '：', '、', '？', '！', '（', '）', '《', '》', '“', '”':
		return true
	default:
		return false
	}
}

func scanNakedLatinMath(path string, lineNo int, source string, fullLine string, hits *[]hit, mode *mathMode) {
	if !latinScanAllowed(source) {
		return
	}
	seen := map[string]bool{}
	scanLineOutsideMath(source, mode, func(token string, prior string, after string) {
		if !canScanLatin(prior, after, token) {
			return
		}
		key := token + "\x00" + strings.TrimSpace(fullLine)
		if seen[key] {
			return
		}
		seen[key] = true
		addHit(hits, "naked_latin_math", path, lineNo, fmt.Sprintf("token=%s %s", token, fullLine))
	})
}

func containsDisplayMath(s string) bool {
	return strings.Contains(s, `\[`) || containsBeginEnv(s, []string{
		"align", "align*", "equation", "equation*", "gather", "gather*",
	})
}

func containsExamSourceNote(s string) bool {
	return strings.Contains(s, "非统考题") ||
		strings.Contains(s, "非统考") ||
		strings.Contains(s, "补充题：（非")
}

func containsScoreNote(s string) bool {
	for _, needle := range []string{
		"本题满分", "本小题满分", "共  分", "共\\,", "每小题",
		"本题共", "考试时间", "考生注意", "答题纸", "答题卡",
		"请把答案", "请将答案", "写在横线上", "横线表示的空位",
		"\\text{分}",
	} {
		if strings.Contains(s, needle) {
			return true
		}
	}
	return texCommandArgContains(s, `\tag{`, "分") || containsParenScoreNote(s)
}

func containsParenScoreNote(s string) bool {
	runes := []rune(s)
	for i, r := range runes {
		if r != '（' && r != '(' {
			continue
		}
		close := '）'
		if r == '(' {
			close = ')'
		}
		for j := i + 1; j < len(runes); j++ {
			if runes[j] == close {
				if isBareScoreText(string(runes[i+1 : j])) {
					return true
				}
				break
			}
		}
	}
	return false
}

func isBareScoreText(s string) bool {
	s = strings.TrimSpace(s)
	if !strings.HasSuffix(s, "分") {
		return false
	}
	prefix := strings.TrimSpace(strings.TrimSuffix(s, "分"))
	if prefix == "" {
		return false
	}
	for _, r := range prefix {
		if unicode.IsDigit(r) || unicode.IsSpace(r) {
			continue
		}
		return false
	}
	return true
}

func texCommandArgContains(s string, command string, needle string) bool {
	start := 0
	for {
		pos := strings.Index(s[start:], command)
		if pos < 0 {
			return false
		}
		argStart := start + pos + len(command)
		depth := 1
		for i := argStart; i < len(s); i++ {
			switch s[i] {
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					if strings.Contains(s[argStart:i], needle) {
						return true
					}
					start = i + 1
					goto nextCommand
				}
			}
		}
		return false
	nextCommand:
	}
}

func containsSolutionMarker(s string) bool {
	return strings.Contains(s, "[解]") ||
		strings.Contains(s, "[证]") ||
		strings.Contains(s, "[解法") ||
		strings.Contains(s, "[证明") ||
		strings.Contains(s, "【解】") ||
		strings.Contains(s, "【证】") ||
		containsInlineSolutionMarker(s)
}

func containsInlineSolutionMarker(s string) bool {
	runes := []rune(s)
	for i, r := range runes {
		if r != '解' {
			continue
		}
		j := i + 1
		for j < len(runes) && unicode.IsSpace(runes[j]) {
			j++
		}
		if j >= len(runes) || (runes[j] != ':' && runes[j] != '：') {
			continue
		}
		prefix := strings.TrimSpace(string(runes[:i]))
		if strings.HasSuffix(prefix, "求") {
			continue
		}
		if prefix == "" ||
			strings.HasSuffix(prefix, `\item`) ||
			strings.HasSuffix(prefix, "）") ||
			strings.HasSuffix(prefix, ")") ||
			strings.HasSuffix(prefix, ".") ||
			strings.HasSuffix(prefix, "．") ||
			strings.HasSuffix(prefix, "、") {
			return true
		}
	}
	return false
}

func containsInlineChoiceOption(s string) bool {
	if strings.Contains(s, `\choices`) || strings.Contains(s, `\choiceentry`) {
		return false
	}
	if strings.Contains(s, `\begin{circlelist}`) || strings.Contains(s, `\end{circlelist}`) {
		return false
	}
	plain := stripInlineMath(s)
	count := 0
	for _, needle := range []string{"(A)", "(B)", "(C)", "(D)", "（A）", "（B）", "（C）", "（D）"} {
		if strings.Contains(plain, needle) {
			count++
		}
	}
	return count >= 2
}

func isStandaloneCircledSubquestionLine(s string) bool {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || strings.HasPrefix(trimmed, `%`) {
		return false
	}
	if strings.HasPrefix(trimmed, `\item`) {
		return false
	}
	if strings.HasPrefix(trimmed, `\circled{`) {
		return true
	}
	r, _ := utf8.DecodeRuneInString(trimmed)
	switch r {
	case '①', '②', '③', '④', '⑤':
		return true
	default:
		return false
	}
}

func containsBadFillBlank(s string) bool {
	if strings.Contains(s, `\underline`) ||
		strings.Contains(s, "________") ||
		strings.Contains(s, "--------") ||
		strings.Contains(s, "————") ||
		strings.Contains(s, "（ ）") ||
		strings.Contains(s, "（）") ||
		strings.Contains(s, "= .") ||
		strings.Contains(s, "=.") ||
		strings.Contains(s, "是 .") {
		return true
	}
	return false
}

func containsFillBlankMisuse(s string) bool {
	if !strings.Contains(s, `\fillinblank{}`) {
		return false
	}
	for _, needle := range []string{
		`_\fillinblank{}`, `^\fillinblank{}`, `\fillinblank{}_`, `\fillinblank{}^`,
		`/\fillinblank{}`, `\fillinblank{}/`,
		`-\fillinblank{}`, `\fillinblank{}-`,
		`content\fillinblank{}`, `img\fillinblank{}`, `paper\fillinblank{}`,
		`\fillinblank{}paper`, `\fillinblank{}fig`, `q\fillinblank{}`,
	} {
		if strings.Contains(s, needle) {
			return true
		}
	}
	return hasLetterAdjacentToFillBlank(s)
}

var fillBlankSpacingPattern = regexp.MustCompile(`(?:\\hfill[ \t　]*|[ \t　]+)\\fillinblank\{\}`)

func containsFillBlankSpacing(s string) bool {
	return fillBlankSpacingPattern.MatchString(s)
}

const numericIntervalEndpointPattern = `(?:[-+]?\d+(?:\.\d+)?|[-+]?\\infty)`

var textWrappedInlineNumericIntervalPattern = regexp.MustCompile(`（[ \t　]*\\\([ \t　]*` + numericIntervalEndpointPattern + `[ \t　]*,[ \t　]*` + numericIntervalEndpointPattern + `[ \t　]*\\\)[ \t　]*）`)
var textWrappedPlainNumericIntervalPattern = regexp.MustCompile(`（[ \t　]*` + numericIntervalEndpointPattern + `[ \t　]*,[ \t　]*` + numericIntervalEndpointPattern + `[ \t　]*）`)

func containsTextWrappedNumericInterval(s string) bool {
	if textWrappedInlineNumericIntervalPattern.MatchString(s) {
		return true
	}
	return textWrappedPlainNumericIntervalPattern.MatchString(stripInlineMath(s))
}

var bareNumericIntervalEndpointScanRe = regexp.MustCompile(`[+-]?(?:\d+(?:\.\d+)?|\.\d+)`)

// containsTextBareNumericIntervalList finds at least two adjacent numeric
// intervals in prose, excluding math spans, command arguments, comments,
// paths, URLs, coordinates, and single intervals.
func containsTextBareNumericIntervalList(line string, mode *mathMode) bool {
	code, _ := splitAtComment(line)
	for i := 0; i < len(code); {
		if *mode != mathNone {
			next, ok := findMathEnd(code[i:], *mode)
			if !ok {
				return false
			}
			i += next
			*mode = mathNone
			continue
		}
		if next, math, openingLen := findMathStart(code[i:]); next == 0 && openingLen > 0 {
			i += openingLen
			*mode = math
			continue
		}
		if code[i] == '\\' {
			i += scanBareCommandInvocation(code[i:])
			continue
		}
		if code[i] == '$' {
			if strings.HasPrefix(code[i:], "$$") {
				i += 2
				*mode = mathDoubleDollar
			} else {
				i++
				*mode = mathDollar
			}
			continue
		}
		if end, ok := parseBareNumericIntervalScan(code, i); ok && !specialBarePathScanAt(code, i) {
			if _, count := parseBareNumericIntervalRunScan(code, i, end); count >= 2 {
				return true
			}
		}
		_, size := utf8.DecodeRuneInString(code[i:])
		i += size
	}
	return false
}

func parseBareNumericIntervalRunScan(code string, start, firstEnd int) (int, int) {
	end, count := firstEnd, 1
	for {
		next := nextBareIntervalStartScan(code, end)
		if next < 0 {
			break
		}
		nextEnd, ok := parseBareNumericIntervalScan(code, next)
		if !ok || specialBarePathScanAt(code, next) {
			break
		}
		end, count = nextEnd, count+1
	}
	return end, count
}

func nextBareIntervalStartScan(code string, end int) int {
	i := end
	space := false
	for i < len(code) {
		r, size := utf8.DecodeRuneInString(code[i:])
		if !unicode.IsSpace(r) {
			break
		}
		space = true
		i += size
	}
	if i < len(code) && (code[i] == ',' || strings.HasPrefix(code[i:], "，")) {
		if code[i] == ',' {
			i++
		} else {
			i += len("，")
		}
		for i < len(code) {
			r, size := utf8.DecodeRuneInString(code[i:])
			if !unicode.IsSpace(r) {
				break
			}
			i += size
		}
		if !strings.HasPrefix(code[i:], "…") && !strings.HasPrefix(code[i:], "...") && !strings.HasPrefix(code[i:], `\dots`) && !strings.HasPrefix(code[i:], `\cdots`) {
			return i
		}
	}
	if strings.HasPrefix(code[i:], "…") {
		for strings.HasPrefix(code[i:], "…") {
			i += len("…")
		}
	} else if strings.HasPrefix(code[i:], "...") {
		i += len("...")
	} else if strings.HasPrefix(code[i:], `\dots`) {
		i += len(`\dots`)
	} else if strings.HasPrefix(code[i:], `\cdots`) {
		i += len(`\cdots`)
	} else if space {
		return i
	} else {
		return -1
	}
	for i < len(code) {
		r, size := utf8.DecodeRuneInString(code[i:])
		if !unicode.IsSpace(r) {
			break
		}
		i += size
	}
	if i < len(code) && (code[i] == ',' || strings.HasPrefix(code[i:], "，")) {
		if code[i] == ',' {
			i++
		} else {
			i += len("，")
		}
		for i < len(code) {
			r, size := utf8.DecodeRuneInString(code[i:])
			if !unicode.IsSpace(r) {
				break
			}
			i += size
		}
	}
	return i
}

func parseBareNumericIntervalScan(code string, start int) (int, bool) {
	if start >= len(code) {
		return 0, false
	}
	left, leftSize := utf8.DecodeRuneInString(code[start:])
	if left != '[' && left != '(' && left != '［' && left != '（' {
		return 0, false
	}
	i := start + leftSize
	for i < len(code) && (code[i] == ' ' || code[i] == '\t') {
		i++
	}
	match := bareNumericIntervalEndpointScanRe.FindStringIndex(code[i:])
	if match == nil || match[0] != 0 {
		return 0, false
	}
	i += match[1]
	for i < len(code) && (code[i] == ' ' || code[i] == '\t') {
		i++
	}
	if i >= len(code) || code[i] != ',' {
		return 0, false
	}
	i++
	for i < len(code) && (code[i] == ' ' || code[i] == '\t') {
		i++
	}
	match = bareNumericIntervalEndpointScanRe.FindStringIndex(code[i:])
	if match == nil || match[0] != 0 {
		return 0, false
	}
	i += match[1]
	for i < len(code) && (code[i] == ' ' || code[i] == '\t') {
		i++
	}
	right, size := utf8.DecodeRuneInString(code[i:])
	if right != ')' && right != ']' && right != '）' && right != '］' {
		return 0, false
	}
	if (left == '(' || left == '（') && (right == ')' || right == '）') {
		return 0, false
	}
	after := i + size
	if after < len(code) && isASCIIDigit(code[after]) {
		return 0, false
	}
	return after, true
}

func scanBareCommandInvocation(code string) int {
	end := texCommandSize(code)
	if end <= 0 {
		return 1
	}
	if end == len(`\verb`) && strings.HasPrefix(code, `\verb`) {
		return skipScanBareCommand(code)
	}
	for end < len(code) {
		start := end
		for start < len(code) && (code[start] == ' ' || code[start] == '\t') {
			start++
		}
		if start >= len(code) || (code[start] != '[' && code[start] != '{') {
			break
		}
		next := scanBareBalancedGroup(code, start)
		if next <= start {
			return len(code)
		}
		end = next
	}
	return end
}

func scanBareBalancedGroup(code string, start int) int {
	open := code[start]
	close := byte('}')
	if open == '[' {
		close = ']'
	}
	depth := 1
	for i := start + 1; i < len(code); i++ {
		if code[i] == '\\' {
			i += texCommandSize(code[i:]) - 1
			continue
		}
		if code[i] == open {
			depth++
		} else if code[i] == close {
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return len(code)
}

func skipScanBareCommand(code string) int {
	end := texCommandSize(code)
	if end < len(code) && code[end] == '*' {
		end++
	}
	if end >= len(code) || unicode.IsSpace(rune(code[end])) {
		return len(code)
	}
	delim := code[end]
	if close := strings.IndexByte(code[end+1:], delim); close >= 0 {
		return end + 1 + close + 1
	}
	return len(code)
}

func specialBarePathScanAt(code string, pos int) bool {
	start := pos
	for start > 0 {
		r, size := utf8.DecodeLastRuneInString(code[:start])
		if unicode.IsSpace(r) {
			break
		}
		start -= size
	}
	end := pos
	for end < len(code) {
		r, size := utf8.DecodeRuneInString(code[end:])
		if unicode.IsSpace(r) {
			break
		}
		end += size
	}
	token := strings.ToLower(code[start:end])
	if strings.Contains(token, `\jobname`) || strings.Contains(token, "http://") || strings.Contains(token, "https://") {
		return true
	}
	for _, ext := range []string{".tex", ".png", ".jpg", ".jpeg", ".pdf", ".svg", ".eps"} {
		if strings.Contains(token, ext) {
			return true
		}
	}
	return strings.Contains(token, "/")
}

func containsInlineLimWithoutDisplaystyle(s string) bool {
	rest := s
	for {
		pos := strings.Index(rest, `\lim`)
		if pos < 0 {
			return false
		}
		before := rest[:pos]
		after := rest[pos:]
		afterLim := strings.TrimLeftFunc(after[len(`\lim`):], unicode.IsSpace)
		if strings.HasPrefix(afterLim, "_") && !strings.HasSuffix(strings.TrimSpace(before), `\displaystyle`) {
			return true
		}
		rest = after[len(`\lim`):]
	}
}

func containsManualPageBreak(s string) bool {
	line := strings.TrimSpace(stripLineComment(s))
	for _, command := range []string{`\newpage`, `\clearpage`, `\pagebreak`, `\pagebreak*`} {
		if line == command {
			return true
		}
		if strings.HasPrefix(line, command+"[") {
			return true
		}
	}
	return false
}

func containsOldTrigSymbol(s string) bool {
	for _, needle := range []string{
		`\operatorname{tg`, `\operatorname{ig`, `\operatorname{ctg`, `\operatorname{cig`, `\operatorname{arctg`, `\operatorname{arcig`,
		`\mathrm{tg`, `\mathrm{ig`, `\mathrm{ctg`, `\mathrm{cig`, `\mathrm{arctg`, `\mathrm{arcig`,
		`\text{tg`, `\text{ig`, `\text{ctg`, `\text{cig`, `\text{arctg`, `\text{arcig`,
		`\tg`, `\ig`, `\ctg`, `\cig`,
	} {
		if strings.Contains(s, needle) {
			return true
		}
	}
	return containsOldTrigWord(s)
}

func containsOldTrigWord(s string) bool {
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 0 {
			break
		}
		if r == '\\' {
			i += size
			for i < len(s) {
				rr, ss := utf8.DecodeRuneInString(s[i:])
				if !unicode.IsLetter(rr) {
					break
				}
				i += ss
			}
			continue
		}
		if isASCIIAlpha(s[i]) {
			start := i
			for i < len(s) && isASCIIAlpha(s[i]) {
				i++
			}
			if isOldTrigToken(s[start:i]) {
				return true
			}
			continue
		}
		i += size
	}
	return false
}

func isOldTrigToken(token string) bool {
	if oldTrigReplacement(token) != "" {
		return true
	}
	for _, prefix := range []string{"arcctg", "arctg", "arcig", "ctg", "cig", "tg", "ig"} {
		if strings.HasPrefix(token, prefix) && isSingleLetterTrigArg(token[len(prefix):]) {
			return true
		}
	}
	return false
}

func oldTrigReplacement(token string) string {
	switch token {
	case "tg", "ig":
		return `\tan`
	case "ctg", "cig":
		return `\cot`
	case "arctg", "arcig":
		return `\arctan`
	case "arcctg":
		return `\operatorname{arccot}`
	default:
		return ""
	}
}

func isSingleLetterTrigArg(arg string) bool {
	return len(arg) == 1 && isASCIIAlpha(arg[0])
}

func isLayoutCommandLine(s string) bool {
	trimmed := strings.TrimSpace(s)
	if looksLikeCoordinateDataLine(trimmed) {
		return true
	}
	for _, prefix := range []string{`\bitmap`, `\repaint`, `\includegraphics`, `\choices`, `\choiceentry`} {
		if strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}
	for _, prefix := range []string{
		`\begin{`, `\end{`, `\draw`, `\path`, `\node`, `\coordinate`, `\foreach`,
		`\makebox`, `\parbox`, `\hspace`, `\vspace`, `\setlength`, `\renewcommand`,
		`\let`, `\global`, `\centering`, `\bfseries`, `\zihao`,
	} {
		if strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}
	return strings.Contains(trimmed, "max width") || strings.Contains(trimmed, "max totalheight") || strings.Contains(trimmed, "img/")
}

func looksLikeCoordinateDataLine(trimmed string) bool {
	if !strings.HasPrefix(trimmed, "(") {
		return false
	}
	count := 0
	for i := 0; i < len(trimmed); {
		for i < len(trimmed) && isASCIISpace(trimmed[i]) {
			i++
		}
		if i == len(trimmed) {
			break
		}
		if trimmed[i] == ';' && strings.TrimSpace(trimmed[i+1:]) == "" {
			break
		}
		if trimmed[i] != '(' {
			return false
		}
		i++
		next, ok := readSignedDecimal(trimmed[i:])
		if !ok {
			return false
		}
		i += next
		for i < len(trimmed) && isASCIISpace(trimmed[i]) {
			i++
		}
		if i >= len(trimmed) || trimmed[i] != ',' {
			return false
		}
		i++
		for i < len(trimmed) && isASCIISpace(trimmed[i]) {
			i++
		}
		next, ok = readSignedDecimal(trimmed[i:])
		if !ok {
			return false
		}
		i += next
		for i < len(trimmed) && isASCIISpace(trimmed[i]) {
			i++
		}
		if i >= len(trimmed) || trimmed[i] != ')' {
			return false
		}
		i++
		count++
	}
	return count >= 2
}

func readSignedDecimal(s string) (int, bool) {
	i := 0
	if i < len(s) && (s[i] == '-' || s[i] == '+') {
		i++
	}
	digits := 0
	for i < len(s) && isASCIIDigit(s[i]) {
		i++
		digits++
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && isASCIIDigit(s[i]) {
			i++
			digits++
		}
	}
	return i, digits > 0
}

func isOldProblemCommandLine(trimmed string) bool {
	return trimmed == `\problem`
}

func isInlineTexDrawingEnvironmentLine(trimmed string) bool {
	for _, env := range []string{
		"tikzpicture",
		"axis",
		"pgfpicture",
		"picture",
		"pspicture",
		"asy",
		"asymptote",
		"tikzcd",
	} {
		if strings.HasPrefix(trimmed, `\begin{`+env+`}`) || strings.HasPrefix(trimmed, `\begin{`+env+`}[`) {
			return true
		}
	}
	return false
}

func indexCommand(s string, command string) int {
	start := 0
	for {
		pos := strings.Index(s[start:], command)
		if pos < 0 {
			return -1
		}
		pos += start
		if commandBoundary(s[pos:], len(command)) {
			return pos
		}
		start = pos + len(command)
	}
}

func commandBoundary(s string, end int) bool {
	if end >= len(s) {
		return true
	}
	r, _ := utf8.DecodeRuneInString(s[end:])
	return !unicode.IsLetter(r)
}

func containsBeginEnv(s string, names []string) bool {
	for start := 0; ; {
		pos := strings.Index(s[start:], `\begin{`)
		if pos < 0 {
			return false
		}
		pos += start
		nameStart := pos + len(`\begin{`)
		nameEnd := strings.IndexByte(s[nameStart:], '}')
		if nameEnd < 0 {
			return false
		}
		name := s[nameStart : nameStart+nameEnd]
		for _, allowed := range names {
			if name == allowed {
				return true
			}
		}
		start = nameStart + nameEnd + 1
	}
}

func containsInlineSubquestionList(s string) bool {
	if strings.Contains(s, `\begin{enumerate}`) {
		return false
	}
	plain := stripInlineMath(s)
	if !hasOrderedLabelSequence(plain) {
		return false
	}
	for _, cue := range []string{"求", "证明", "求证", "写出", "计算", "判断", "作", "问", "试问"} {
		if strings.Contains(plain, "（1）"+cue) || strings.Contains(plain, "(1)"+cue) ||
			strings.Contains(plain, "1）"+cue) || strings.Contains(plain, "1)"+cue) {
			return true
		}
	}
	return false
}

func containsInlineConditionList(s string) bool {
	if strings.Contains(s, `\begin{circlelist}`) {
		return false
	}
	plain := stripInlineMath(s)
	if countCircledMarkers(s) >= 2 && hasConditionCue(plain) {
		return true
	}
	if hasConditionCue(plain) && hasOrderedLabelSequence(plain) {
		return true
	}
	return false
}

func containsUnitFillBlankLayout(s string) bool {
	const blank = `\fillinblank{}`
	pos := strings.Index(s, blank)
	if pos < 0 {
		return false
	}
	before := s[:pos]
	if hasUnitImmediatelyBeforeBlank(before) {
		return true
	}
	after := s[pos+len(blank):]
	if strings.HasPrefix(strings.TrimLeftFunc(after, unicode.IsSpace), `\(`) {
		return false
	}
	return false
}

func hasUnitImmediatelyBeforeBlank(before string) bool {
	trimmed := strings.TrimRightFunc(before, unicode.IsSpace)
	if trimmed == "" {
		return false
	}
	if strings.HasSuffix(trimmed, `\)`) {
		start := strings.LastIndex(trimmed, `\(`)
		if start >= 0 {
			return containsTeXUnitToken(trimmed[start:])
		}
	}
	for _, suffix := range []string{"cm^2", "cm²", "mm^2", "mm²", "km^2", "km²", "cm", "mm", "km"} {
		if strings.HasSuffix(trimmed, suffix) {
			return true
		}
	}
	return false
}

func containsTeXUnitToken(s string) bool {
	for _, unit := range []string{
		`\mathrm{cm`, `\mathrm{mm`, `\mathrm{km`, `\mathrm{m`,
		`\text{ cm`, `\text{cm`, `\text{ mm`, `\text{mm`, `\text{ km`, `\text{km`, `\text{ m`, `\text{m`,
	} {
		if strings.Contains(s, unit) {
			return true
		}
	}
	return false
}

func containsBareUnitText(plain string) bool {
	runes := []rune(plain)
	for i, r := range runes {
		if !unicode.IsDigit(r) {
			continue
		}
		j := i + 1
		for j < len(runes) && (unicode.IsDigit(runes[j]) || runes[j] == '.') {
			j++
		}
		for j < len(runes) && unicode.IsSpace(runes[j]) {
			j++
		}
		for _, unit := range []string{"cm", "mm", "km"} {
			if hasRunePrefix(runes[j:], unit) {
				return true
			}
		}
		if hasBareMeterUnitPrefix(runes[j:]) {
			return true
		}
	}
	return strings.Contains(plain, "cm^2") || strings.Contains(plain, "m^2") ||
		strings.Contains(plain, "cm²") || strings.Contains(plain, "m²")
}

func containsNumberUnitWithoutSpace(line string) bool {
	for i := 0; i < len(line); i++ {
		if !isASCIIDigit(line[i]) {
			continue
		}
		end, ok := readDecimalNumberEnd(line[i:])
		if !ok {
			continue
		}
		if hasUnitCommandWithoutSpace(line[i+end:]) {
			return true
		}
		i += end - 1
	}
	return false
}

func readDecimalNumberEnd(s string) (int, bool) {
	if s == "" || !isASCIIDigit(s[0]) {
		return 0, false
	}
	i := 0
	for i < len(s) && isASCIIDigit(s[i]) {
		i++
	}
	if i < len(s) && s[i] == '.' && i+1 < len(s) && isASCIIDigit(s[i+1]) {
		i += 2
		for i < len(s) && isASCIIDigit(s[i]) {
			i++
		}
	}
	return i, true
}

func hasUnitCommandWithoutSpace(s string) bool {
	for _, command := range []string{`\text{`, `\mathrm{`} {
		if !strings.HasPrefix(s, command) {
			continue
		}
		arg, ok := readSimpleBraceArg(s[len(command)-1:])
		if !ok || arg == "" {
			return false
		}
		first, _ := utf8.DecodeRuneInString(arg)
		if unicode.IsSpace(first) || first == '~' || first == '\\' {
			return false
		}
		return startsWithKnownUnit(arg)
	}
	return false
}

func readSimpleBraceArg(s string) (string, bool) {
	if s == "" || s[0] != '{' {
		return "", false
	}
	for i := 1; i < len(s); i++ {
		if s[i] == '}' {
			return s[1:i], true
		}
		if s[i] == '{' {
			return "", false
		}
	}
	return "", false
}

func startsWithKnownUnit(arg string) bool {
	for _, unit := range knownUnitPrefixes {
		if strings.HasPrefix(arg, unit) {
			return true
		}
	}
	return false
}

var knownUnitPrefixes = []string{
	"cm", "mm", "km", "kg", "g", "m", "L", "l", "s", "min", "h",
	"厘米", "毫米", "千米", "米", "千克", "克", "秒", "分", "小时", "寸",
}

func hasBareMeterUnitPrefix(runes []rune) bool {
	if len(runes) == 0 || runes[0] != 'm' {
		return false
	}
	if len(runes) == 1 {
		return true
	}
	next := runes[1]
	if unicode.IsLetter(next) {
		return false
	}
	if unicode.IsSpace(next) {
		for _, r := range runes[2:] {
			if unicode.IsSpace(r) {
				continue
			}
			next = r
			break
		}
	}
	return next != '-' && next != '+' && next != '=' && next != '<' && next != '>' && next != ')' && next != '）'
}

func hasOrderedLabelSequence(s string) bool {
	return (strings.Contains(s, "（1）") && strings.Contains(s, "（2）")) ||
		(strings.Contains(s, "(1)") && strings.Contains(s, "(2)")) ||
		(strings.Contains(s, "1）") && strings.Contains(s, "2）")) ||
		(strings.Contains(s, "1)") && strings.Contains(s, "2)")) ||
		(strings.Contains(s, "①") && strings.Contains(s, "②"))
}

func hasConditionCue(s string) bool {
	for _, cue := range []string{"下列命题", "下列条件", "下列结论", "下列说法", "下列判断", "下列论断", "以下命题", "以下条件", "以下结论", "以下说法", "以下判断", "以下论断", "有下列", "有以下", "给出下列", "给出以下", "满足下列", "满足以下", "结论如下"} {
		if strings.Contains(s, cue) {
			return true
		}
	}
	return false
}

func countCircledMarkers(s string) int {
	count := strings.Count(s, `\circled{`)
	for _, r := range s {
		switch r {
		case '①', '②', '③', '④', '⑤':
			count++
		}
	}
	return count
}

func containsUnitToken(s string) bool {
	for _, unit := range []string{`\mathrm{cm`, `\mathrm{mm`, `\mathrm{km`, `\mathrm{m`, `\text{ cm`, `\text{cm`, `\text{ mm`, `\text{mm`, `\text{ km`, `\text{km`} {
		if strings.Contains(s, unit) {
			return true
		}
	}
	for _, unit := range []string{"cm^2", "m^2", "cm²", "m²", "cm", "mm", "km", "m"} {
		if containsASCIIUnitToken(s, unit) {
			return true
		}
	}
	return false
}

func containsASCIIUnitToken(s, unit string) bool {
	for start := 0; ; {
		idx := strings.Index(s[start:], unit)
		if idx < 0 {
			return false
		}
		idx += start
		beforeOK := idx == 0 || !isASCIIAlpha(s[idx-1])
		afterIdx := idx + len(unit)
		afterOK := afterIdx >= len(s) || !isASCIIAlpha(s[afterIdx])
		if beforeOK && afterOK {
			return true
		}
		start = idx + 1
	}
}

func hasRunePrefix(runes []rune, prefix string) bool {
	p := []rune(prefix)
	if len(runes) < len(p) {
		return false
	}
	for i := range p {
		if runes[i] != p[i] {
			return false
		}
	}
	if len(runes) == len(p) {
		return true
	}
	next := runes[len(p)]
	return !unicode.IsLetter(next)
}

func containsBadSubnumDun(s string) bool {
	runes := []rune(s)
	for i, r := range runes {
		if !unicode.IsDigit(r) || (i > 0 && isWordRune(runes[i-1])) {
			continue
		}
		prefixEnd := i
		if i > 0 && (runes[i-1] == '（' || runes[i-1] == '(') {
			prefixEnd = i - 1
		}
		if isSubnumReferencePrefix(string(runes[:prefixEnd])) {
			continue
		}
		j := i + 1
		for j < len(runes) && unicode.IsDigit(runes[j]) {
			j++
		}
		tail := string(runes[j:])
		if strings.HasPrefix(tail, "）、") || strings.HasPrefix(tail, ")、") {
			return true
		}
	}
	return false
}

func containsBadSubnumASCII(s string) bool {
	runes := []rune(s)
	for i, r := range runes {
		if r != '(' {
			continue
		}
		j := i + 1
		if j >= len(runes) || !unicode.IsDigit(runes[j]) {
			continue
		}
		for j < len(runes) && unicode.IsDigit(runes[j]) {
			j++
		}
		if j >= len(runes) || runes[j] != ')' {
			continue
		}
		rest := strings.TrimLeftFunc(string(runes[j+1:]), unicode.IsSpace)
		if rest == "" {
			continue
		}
		first, _ := firstRune(rest)
		if isCJK(first) || first == '[' || first == '【' {
			return true
		}
	}
	return false
}

func containsBadSubnumFullwidth(s string) bool {
	runes := []rune(s)
	for i, r := range runes {
		if r != '（' {
			continue
		}
		j := i + 1
		if j >= len(runes) || !isSubnumLabelRune(runes[j]) {
			continue
		}
		for j < len(runes) && isSubnumLabelRune(runes[j]) {
			j++
		}
		if j >= len(runes) || runes[j] != '）' {
			continue
		}
		inner := string(runes[i+1 : j])
		if !isLikelySubnumInner(inner) || isSubnumReferencePrefix(string(runes[:i])) {
			continue
		}
		rest := strings.TrimLeftFunc(string(runes[j+1:]), unicode.IsSpace)
		if rest == "" {
			continue
		}
		first, _ := firstRune(rest)
		if isCJK(first) || first == '[' || first == '【' || first == '\\' {
			return true
		}
	}
	return false
}

func isLikelySubnumInner(inner string) bool {
	inner = strings.TrimSpace(inner)
	if inner == "" {
		return false
	}
	if n, err := strconv.Atoi(inner); err == nil {
		return n >= 1 && n <= 9
	}
	runes := []rune(inner)
	if len(runes) == 1 && ((runes[0] >= 'a' && runes[0] <= 'z') || (runes[0] >= 'A' && runes[0] <= 'Z')) {
		return true
	}
	for _, r := range runes {
		if !((r >= 'Ⅰ' && r <= 'Ⅻ') || (r >= 'ⅰ' && r <= 'ⅻ')) {
			return false
		}
	}
	return len(runes) <= 4
}

func isSubnumReferencePrefix(prefix string) bool {
	prefix = strings.TrimSpace(prefix)
	for _, cue := range []string{
		"图", "本题", "问题", "条件", "方程", "方程组", "式", "由", "在", "按",
		"对", "对于", "根据", "利用", "讨论", "类似于", "针对", "设", "第",
		"取", "是", "为", "与", "服从", "用", "将", "比", "以", "性质",
		"结合", "计算", "试用", "请将", "现对", "说明", "比较", "满足",
	} {
		if strings.HasSuffix(prefix, cue) {
			return true
		}
	}
	return false
}

func isSubnumLabelRune(r rune) bool {
	return unicode.IsDigit(r) ||
		(r >= 'a' && r <= 'z') ||
		(r >= 'A' && r <= 'Z') ||
		(r >= 'Ⅰ' && r <= 'Ⅻ') ||
		(r >= 'ⅰ' && r <= 'ⅻ')
}

func containsNakedAxis(s string) bool {
	for _, needle := range []string{
		"x 轴", "y 轴", "z 轴", "x轴", "y轴", "z轴",
		"X 轴", "Y 轴", "Z 轴", "X轴", "Y轴", "Z轴",
	} {
		if strings.Contains(s, needle) {
			return true
		}
	}
	return false
}

func containsThenVarEq(s string) bool {
	for _, marker := range []string{"则", "那么"} {
		rest := s
		for {
			pos := strings.Index(rest, marker)
			if pos < 0 {
				break
			}
			after := strings.TrimLeftFunc(rest[pos+len(marker):], unicode.IsSpace)
			runes := []rune(after)
			if len(runes) >= 2 && isLatin(runes[0]) {
				j := 1
				for j < len(runes) && unicode.IsSpace(runes[j]) {
					j++
				}
				if j < len(runes) && runes[j] == '=' {
					return true
				}
			}
			rest = rest[pos+len(marker):]
		}
	}
	runes := []rune(strings.TrimSpace(s))
	return len(runes) >= 2 && isLatin(runes[0]) && runes[1] == '='
}

func latinScanAllowed(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return false
	}
	if strings.HasPrefix(trimmed, `%`) {
		return false
	}
	for _, prefix := range []string{
		`\bitmap`, `\repaint`, `\includegraphics`, `\choices`, `\choiceentry`,
		`\answer`, `\section`, `\chapter`, `\item`,
	} {
		if strings.HasPrefix(trimmed, prefix) {
			return false
		}
	}
	if strings.Contains(line, "img/") || strings.Contains(line, "content/") || strings.Contains(line, "max width") {
		return false
	}
	return true
}

func scanLineOutsideMath(line string, mode *mathMode, onToken func(token string, prior string, after string)) {
	var out strings.Builder
	for i := 0; i < len(line); {
		if *mode != mathNone {
			next, ok := findMathEnd(line[i:], *mode)
			if !ok {
				return
			}
			out.WriteString(line[i : i+next])
			i += next
			*mode = mathNone
			continue
		}

		nextMath, nextMode, openingLen := findMathStart(line[i:])
		if nextMath == 0 {
			if openingLen <= 0 {
				return
			}
			out.WriteString(line[i : i+openingLen])
			i += openingLen
			*mode = nextMode
			continue
		}
		if nextMath > 0 {
			segment := line[i : i+nextMath]
			scanTextSegmentForLatin(segment, out.String(), onToken)
			out.WriteString(segment)
			i += nextMath
			continue
		}

		scanTextSegmentForLatin(line[i:], out.String(), onToken)
		return
	}
}

func scanTextSegmentForLatin(segment string, prior string, onToken func(token string, prior string, after string)) {
	var out strings.Builder
	for i := 0; i < len(segment); {
		if segment[i] == '%' && !isEscaped(segment, i) {
			return
		}
		if segment[i] == '\\' {
			size := texCommandSize(segment[i:])
			out.WriteString(segment[i : i+size])
			i += size
			continue
		}
		token, size, ok := readLatinMathToken(segment[i:])
		if ok {
			onToken(token, prior+out.String(), segment[i+size:])
			out.WriteString(segment[i : i+size])
			i += size
			continue
		}
		r, size := utf8.DecodeRuneInString(segment[i:])
		out.WriteRune(r)
		i += size
	}
}

func isEscaped(s string, pos int) bool {
	backslashes := 0
	for i := pos - 1; i >= 0 && s[i] == '\\'; i-- {
		backslashes++
	}
	return backslashes%2 == 1
}

func texCommandSize(s string) int {
	if len(s) == 0 || s[0] != '\\' {
		return 0
	}
	i := 1
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		if !unicode.IsLetter(r) {
			break
		}
		i += size
	}
	if i == 1 && len(s) > 1 {
		_, size := utf8.DecodeRuneInString(s[1:])
		return 1 + size
	}
	return i
}

func readLatinMathToken(s string) (string, int, bool) {
	if s == "" || !isASCIIAlpha(s[0]) {
		return "", 0, false
	}
	i := 0
	for i < len(s) {
		c := s[i]
		if isASCIIAlpha(c) || isASCIIDigit(c) || c == '\'' {
			i++
			continue
		}
		if c == '_' {
			next := readSubscriptTail(s[i:])
			if next == 0 {
				break
			}
			i += next
			continue
		}
		break
	}
	if i == 0 {
		return "", 0, false
	}
	token := s[:i]
	if !looksLikeMathLatin(token) {
		return "", 0, false
	}
	return token, i, true
}

func readSubscriptTail(s string) int {
	if !strings.HasPrefix(s, "_") || len(s) == 1 {
		return 0
	}
	if s[1] == '{' {
		i := 2
		for i < len(s) && s[i] != '}' {
			if !isASCIIDigit(s[i]) && !isASCIIAlpha(s[i]) {
				return 0
			}
			i++
		}
		if i < len(s) && s[i] == '}' {
			return i + 1
		}
		return 0
	}
	if isASCIIDigit(s[1]) || isASCIIAlpha(s[1]) {
		return 2
	}
	return 0
}

func looksLikeMathLatin(token string) bool {
	if token == "" {
		return false
	}
	switch token {
	case "cm", "mm", "km", "kg", "max", "min", "width", "height", "true", "false",
		"sin", "cos", "tan", "cot", "tg", "ctg", "lg", "log", "ln", "Rt", "No":
		return false
	}
	hasUpper := false
	hasLower := false
	hasMathMark := false
	for i := 0; i < len(token); i++ {
		c := token[i]
		if c >= 'A' && c <= 'Z' {
			hasUpper = true
		}
		if c >= 'a' && c <= 'z' {
			hasLower = true
		}
		if isASCIIDigit(c) || c == '_' || c == '\'' {
			hasMathMark = true
		}
	}
	if hasMathMark {
		return true
	}
	if hasUpper && !hasLower && len(token) <= 8 {
		return true
	}
	if hasLower && !hasUpper && len(token) == 1 {
		return true
	}
	return false
}

func canScanLatin(prior string, after string, token string) bool {
	prev := previousRune(prior)
	next := firstRuneOrZero(after)
	if prev == '\\' {
		return false
	}
	if isASCIIWordRune(prev) || isASCIIWordRune(next) {
		return false
	}
	if looksLikeRomanLabelToken(prior, after, token) {
		return false
	}
	nextNonSpace := firstNonSpace(after)
	if looksLikeChoiceAnswerToken(prior, after, token) || looksLikeUnitToken(prior, after, token) {
		return false
	}
	if looksLikeChoiceLabelText(prior, after, token) {
		return false
	}
	if isSingleChoiceLetter(token) && (prev == '(' || prev == '（' || nextNonSpace == ')' || nextNonSpace == '）' || nextNonSpace == '.' || nextNonSpace == '．') {
		return false
	}
	switch nextNonSpace {
	case '<', '>', '^', '_':
		return false
	}
	if followsMathCommand(prior) {
		return false
	}
	if nextNonSpace == '=' {
		return true
	}
	return hasLatinMathContext(prior, after, token)
}

func looksLikeChoiceLabelText(prior string, after string, token string) bool {
	if !isSingleChoiceLetter(token) {
		return false
	}
	prev := beforeNonSpace(prior)
	next := firstNonSpace(after)
	trimmedPrior := strings.TrimRightFunc(prior, unicode.IsSpace)
	trimmedAfter := strings.TrimLeftFunc(after, unicode.IsSpace)
	if strings.HasSuffix(trimmedPrior, "对于") || strings.HasSuffix(trimmedPrior, "选项") {
		return true
	}
	if isChoiceLabelBoundary(prev) {
		switch next {
		case ':', '：', '、':
			return true
		}
	}
	if hasChoiceVerdictAfter(trimmedAfter) || hasChoiceListVerdictAfter(trimmedAfter) {
		return true
	}
	if hasChoiceItemVerdictAfter(trimmedAfter) {
		return true
	}
	if hasChoiceJudgementAfter(trimmedAfter) {
		return true
	}
	if isChoiceLabelBoundary(prev) || strings.HasSuffix(strings.TrimRightFunc(prior, unicode.IsSpace), "选项") {
		for _, prefix := range []string{"图", "中", "项"} {
			if strings.HasPrefix(trimmedAfter, prefix) {
				return true
			}
		}
	}
	if looksLikeNonMathTextLabel(prior, after, token) {
		return true
	}
	return false
}

func looksLikeChoiceAnswerToken(prior string, after string, token string) bool {
	if len(token) <= 1 || len(token) > 4 {
		return false
	}
	for i := 0; i < len(token); i++ {
		if token[i] < 'A' || token[i] > 'D' {
			return false
		}
	}
	trimmedPrior := strings.TrimRightFunc(prior, unicode.IsSpace)
	if !(strings.HasSuffix(trimmedPrior, "故选") ||
		strings.HasSuffix(trimmedPrior, "选") ||
		strings.HasSuffix(trimmedPrior, "答案") ||
		strings.HasSuffix(trimmedPrior, "应选")) {
		return false
	}
	next := firstNonSpace(after)
	return next == 0 || isVerdictTerminator(next) || next == '}'
}

func looksLikeUnitToken(prior string, after string, token string) bool {
	switch token {
	case "m", "s", "h":
	default:
		return false
	}
	prev := beforeNonSpace(prior)
	next := firstNonSpace(after)
	if prev == '/' || next == '/' {
		return true
	}
	window := lastRunes(prior, 6) + firstRunes(after, 6)
	return strings.Contains(window, "单位")
}

func isChoiceLabelBoundary(r rune) bool {
	return isLabelBoundary(r) || r == ',' || r == '，'
}

func hasChoiceVerdictAfter(s string) bool {
	for _, prefix := range []string{"正确", "错误", "对", "错"} {
		if !strings.HasPrefix(s, prefix) {
			continue
		}
		rest := s[len(prefix):]
		if rest == "" {
			return true
		}
		next, _ := utf8.DecodeRuneInString(rest)
		return unicode.IsSpace(next) || isVerdictTerminator(next)
	}
	return false
}

func hasChoiceListVerdictAfter(s string) bool {
	if !strings.HasPrefix(s, "、") {
		return false
	}
	rest := strings.TrimLeftFunc(s[len("、"):], unicode.IsSpace)
	if rest == "" || !isASCIIAlpha(rest[0]) {
		return false
	}
	token := rest[:1]
	if !isSingleChoiceLetter(token) {
		return false
	}
	return hasChoiceVerdictAfter(strings.TrimLeftFunc(rest[1:], unicode.IsSpace))
}

func hasChoiceItemVerdictAfter(s string) bool {
	if !strings.HasPrefix(s, "项") {
		return false
	}
	return hasChoiceVerdictAfter(strings.TrimLeftFunc(s[len("项"):], unicode.IsSpace))
}

func hasChoiceJudgementAfter(s string) bool {
	for _, prefix := range []string{"有可能", "不一定成立", "一定成立", "成立", "不成立", "选项正确", "选项错误"} {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

func looksLikeNonMathTextLabel(prior string, after string, token string) bool {
	if !isSingleChoiceLetter(token) {
		return false
	}
	window := lastRunes(prior, 8) + firstRunes(after, 12)
	for _, cue := range []string{"中学", "学校", "两校", "标准", "原料", "品种", "方案", "班级", "组别", "图号"} {
		if strings.Contains(window, cue) {
			return true
		}
	}
	return false
}

func isVerdictTerminator(r rune) bool {
	switch r {
	case '.', '．', '。', ',', '，', ';', '；', ':', '：', '、', ')', '）':
		return true
	default:
		return false
	}
}

func looksLikeRomanLabelToken(prior string, after string, token string) bool {
	if !isRomanToken(token) {
		return false
	}
	prev := beforeNonSpace(prior)
	next := firstNonSpace(after)
	if (prev == '(' || prev == '（') && (next == ')' || next == '）') {
		return true
	}
	return isLabelBoundary(prev) && (next == ')' || next == '）')
}

func isRomanToken(token string) bool {
	if token == "" || len(token) > 5 {
		return false
	}
	for i := 0; i < len(token); i++ {
		switch token[i] {
		case 'I', 'V', 'X', 'i', 'v', 'x':
		default:
			return false
		}
	}
	return true
}

func isSingleChoiceLetter(token string) bool {
	return len(token) == 1 && token[0] >= 'A' && token[0] <= 'D'
}

func followsMathCommand(prior string) bool {
	trimmed := strings.TrimRightFunc(prior, unicode.IsSpace)
	for _, suffix := range []string{
		`\sin`, `\cos`, `\tan`, `\cot`, `\tg`, `\ctg`, `\log`, `\ln`, `\lg`,
		`\frac`, `\sqrt`, `\triangle`, `\angle`,
	} {
		if strings.HasSuffix(trimmed, suffix) {
			return true
		}
	}
	return false
}

func hasLatinMathContext(prior string, after string, token string) bool {
	if tokenHasMathMark(token) {
		return true
	}
	window := lastRunes(prior, 18) + firstRunes(after, 18)
	for _, cue := range []string{
		"点", "直线", "线段", "射线", "曲线", "圆", "圆心", "半径", "直径", "弦", "弧",
		"边", "角", "顶点", "底面", "侧面", "平面", "截面", "棱", "侧棱", "坐标",
		"横坐标", "纵坐标", "轴", "函数", "数列", "方程", "不等式", "集合", "参数",
		"变量", "自然数", "整数", "实数", "复数", "项", "乘积", "长度", "高度", "面积",
		"体积", "中点", "端点", "交", "垂直", "平行", "过", "连", "连接", "沿", "到",
		"在", "与", "为", "是", "的", "求", "设", "若", "则", "单位", "米",
	} {
		if strings.Contains(window, cue) {
			return true
		}
	}
	return false
}

func tokenHasMathMark(token string) bool {
	for i := 0; i < len(token); i++ {
		if isASCIIDigit(token[i]) || token[i] == '_' || token[i] == '\'' {
			return true
		}
	}
	return false
}

func firstRunes(s string, n int) string {
	var out strings.Builder
	count := 0
	for _, r := range s {
		if count >= n {
			break
		}
		out.WriteRune(r)
		count++
	}
	return out.String()
}

func lastRunes(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[len(runes)-n:])
}

func findMathStart(s string) (int, mathMode, int) {
	best := -1
	mode := mathNone
	openingLen := 0
	for _, candidate := range []struct {
		needle string
		mode   mathMode
	}{
		{`\(`, mathInlineParen},
		{`\[`, mathDisplayBracket},
		{`\begin{align`, mathEnv},
		{`\begin{aligned`, mathEnv},
		{`\begin{equation`, mathEnv},
		{`\begin{gather`, mathEnv},
		{`\begin{cases`, mathEnv},
		{`\begin{array`, mathEnv},
		{`\begin{matrix`, mathEnv},
		{`\begin{pmatrix`, mathEnv},
		{`\begin{bmatrix`, mathEnv},
		{`\begin{vmatrix`, mathEnv},
		{`\begin{split`, mathEnv},
		{`\begin{multline`, mathEnv},
		{`$$`, mathDoubleDollar},
		{`$`, mathDollar},
	} {
		pos := strings.Index(s, candidate.needle)
		if pos >= 0 && (best < 0 || pos < best) {
			best = pos
			mode = candidate.mode
			openingLen = len(candidate.needle)
		}
	}
	return best, mode, openingLen
}

func findMathEnd(s string, mode mathMode) (int, bool) {
	switch mode {
	case mathInlineParen:
		return findEndAfter(s, `\)`)
	case mathDisplayBracket:
		return findEndAfter(s, `\]`)
	case mathDollar:
		return findEndAfter(s, `$`)
	case mathDoubleDollar:
		return findEndAfter(s, `$$`)
	case mathEnv:
		return findAnyEnvEnd(s)
	default:
		return 0, true
	}
}

func findEndAfter(s string, end string) (int, bool) {
	pos := strings.Index(s, end)
	if pos < 0 {
		return len(s), false
	}
	return pos + len(end), true
}

func findAnyEnvEnd(s string) (int, bool) {
	best := -1
	bestEnd := ""
	for _, end := range []string{
		`\end{align}`, `\end{align*}`, `\end{aligned}`, `\end{equation}`, `\end{equation*}`,
		`\end{gather}`, `\end{gather*}`, `\end{cases}`, `\end{array}`, `\end{matrix}`,
		`\end{pmatrix}`, `\end{bmatrix}`, `\end{vmatrix}`, `\end{split}`, `\end{multline}`,
		`\end{multline*}`,
	} {
		pos := strings.Index(s, end)
		if pos >= 0 && (best < 0 || pos < best) {
			best = pos
			bestEnd = end
		}
	}
	if best < 0 {
		return len(s), false
	}
	return best + len(bestEnd), true
}

func hasLetterAdjacentToFillBlank(s string) bool {
	needle := `\fillinblank{}`
	start := 0
	for {
		pos := strings.Index(s[start:], needle)
		if pos < 0 {
			return false
		}
		abs := start + pos
		before := previousRune(s[:abs])
		after := nextRune(s[abs+len(needle):])
		if (isLatin(before) && !endsWithControlWord(s[:abs])) || isLatin(after) {
			return true
		}
		start = abs + len(needle)
	}
}

func endsWithControlWord(s string) bool {
	if s == "" {
		return false
	}
	i := len(s) - 1
	for i >= 0 {
		b := s[i]
		if !((b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')) {
			break
		}
		i--
	}
	return i >= 0 && i < len(s)-1 && s[i] == '\\'
}

func stripInlineMath(s string) string {
	var out strings.Builder
	for i := 0; i < len(s); {
		rest := s[i:]
		if strings.HasPrefix(rest, `\(`) {
			if end := strings.Index(rest[2:], `\)`); end >= 0 {
				i += 2 + end + 2
				out.WriteByte(' ')
				continue
			}
		}
		if strings.HasPrefix(rest, "$") {
			if end := strings.Index(rest[1:], "$"); end >= 0 {
				i += 1 + end + 1
				out.WriteByte(' ')
				continue
			}
		}
		r, size := firstRune(rest)
		out.WriteRune(r)
		i += size
	}
	return out.String()
}

func previousRune(s string) rune {
	var last rune
	for _, r := range s {
		last = r
	}
	return last
}

func nextRune(s string) rune {
	for _, r := range s {
		return r
	}
	return 0
}

func sectionName(line string) (string, bool) {
	start := strings.Index(line, "{")
	if start < 0 {
		return "", false
	}
	end := strings.Index(line[start+1:], "}")
	if end < 0 {
		return "", false
	}
	return line[start+1 : start+1+end], true
}

func allowedSection(name string) bool {
	switch name {
	case "单选题", "多选题", "填空题", "解答题":
		return true
	default:
		return isSpecialProblemSection(name) && isAllowedSpecialSectionName(name)
	}
}

func isSpecialProblemSection(name string) bool {
	for _, base := range specialProblemSectionBases {
		if name == base || strings.HasPrefix(name, base+"：") {
			return true
		}
	}
	return false
}

var specialProblemSectionBases = []string{"附加题", "选做题", "选作题", "选考题", "选答题", "参考题"}

var specialProblemSectionSuffixes = []string{"", "：选择题", "：单选题", "：多选题", "：填空题", "：解答题"}

func isAllowedSpecialSectionName(name string) bool {
	for _, base := range specialProblemSectionBases {
		for _, suffix := range specialProblemSectionSuffixes {
			if name == base+suffix {
				return true
			}
		}
	}
	return false
}

func containsExamOrganizationLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "%") {
		return false
	}
	switch {
	case strings.HasPrefix(trimmed, `\additionalproblemsection`),
		strings.HasPrefix(trimmed, `\referenceproblemsection`),
		strings.HasPrefix(trimmed, `\optionalproblemsection`):
		return true
	case strings.HasPrefix(trimmed, `\noindent\textbf{【选修`):
		return true
	case strings.Contains(trimmed, "请考生") && (strings.Contains(trimmed, "任选") || strings.Contains(trimmed, "选做")):
		return true
	case strings.Contains(trimmed, "任选一题") || strings.Contains(trimmed, "选作一题") ||
		strings.Contains(trimmed, "多做") && strings.Contains(trimmed, "计分"):
		return true
	case isChoiceCountOrganizationLine(trimmed):
		return true
	default:
		return isLegacySectionOrganizationLine(trimmed)
	}
}

func isLegacySectionOrganizationLine(trimmed string) bool {
	var command string
	switch {
	case strings.HasPrefix(trimmed, `\section{`):
		command = `\section{`
	case strings.HasPrefix(trimmed, `\section*{`):
		command = `\section*{`
	case strings.HasPrefix(trimmed, `\subsection{`):
		command = `\subsection{`
	case strings.HasPrefix(trimmed, `\subsection*{`):
		command = `\subsection*{`
	default:
		return false
	}
	name, ok := sectionName(trimmed)
	if !ok {
		return false
	}
	if strings.Contains(name, "必考题") || strings.Contains(name, "必考部分") {
		return true
	}
	if !containsSpecialProblemSectionLabel(name) {
		return false
	}
	if command == `\section{` {
		return !allowedSection(name)
	}
	return true
}

func containsSpecialProblemSectionLabel(name string) bool {
	for _, base := range specialProblemSectionBases {
		if strings.Contains(name, base) {
			return true
		}
	}
	return false
}

func isChoiceCountOrganizationLine(trimmed string) bool {
	trimmed = strings.TrimSpace(strings.TrimRight(trimmed, ".。"))
	switch trimmed {
	case "三选二", "三选一", "二选一", "四选一", "二选二", "三选三":
		return true
	}
	if strings.HasPrefix(trimmed, "三选一") || strings.HasPrefix(trimmed, "三选二") || strings.HasPrefix(trimmed, "二选一") {
		return true
	}
	return false
}

func containsOptionalBracketLabel(line string) bool {
	return len(findOptionalBracketLabels(line)) > 0
}

func containsOptionalItemLabel(line string) bool {
	for start := 0; start < len(line); {
		pos := strings.Index(line[start:], `\item[`)
		if pos < 0 {
			return false
		}
		abs := start + pos
		rest := line[abs:]
		for _, label := range []string{`A`, `B`, `C`, `D`} {
			if strings.HasPrefix(rest, `\item[\textbf{`+label+`.}]`) {
				return true
			}
		}
		start = abs + len(`\item[`)
	}
	return false
}

func containsManualEnumerateItemLabel(line string) bool {
	for _, needle := range []string{
		`\item[(1)]`,
		`\item[(2)]`,
		`\item[(3)]`,
		`\item[(4)]`,
		`\item[(5)]`,
		`\item[(i)]`,
		`\item[(ii)]`,
		`\item[(iii)]`,
	} {
		if strings.Contains(line, needle) {
			return true
		}
	}
	return false
}

type optionalBracketLabel struct {
	start int
	end   int
	label string
}

func findOptionalBracketLabels(line string) []optionalBracketLabel {
	var labels []optionalBracketLabel
	for i := 0; i < len(line); {
		if m, ok := readOptionalBracketLabel(line, i); ok {
			labels = append(labels, m)
			i = m.end
			continue
		}
		_, size := utf8.DecodeRuneInString(line[i:])
		if size <= 0 {
			size = 1
		}
		i += size
	}
	return labels
}

func readOptionalBracketLabel(line string, start int) (optionalBracketLabel, bool) {
	patterns := []struct {
		prefix string
		suffix string
	}{
		{`【`, `】`},
		{`【\(`, `\)】`},
		{`【\(\mathrm{`, `}\)】`},
		{`\(\text{【`, `】}\)`},
	}
	for _, pattern := range patterns {
		if !strings.HasPrefix(line[start:], pattern.prefix) {
			continue
		}
		innerStart := start + len(pattern.prefix)
		rest := line[innerStart:]
		if len(rest) == 0 {
			continue
		}
		label := rest[:1]
		if label < "A" || label > "D" {
			continue
		}
		if !strings.HasPrefix(rest[1:], pattern.suffix) {
			continue
		}
		return optionalBracketLabel{
			start: start,
			end:   innerStart + 1 + len(pattern.suffix),
			label: label,
		}, true
	}
	return optionalBracketLabel{}, false
}

func addHit(hits *[]hit, category string, path string, line int, text string) {
	*hits = append(*hits, hit{
		category: category,
		zone:     hitZone(category),
		path:     path,
		line:     line,
		text:     strings.Join(strings.Fields(text), " "),
	})
}

func hitZone(category string) string {
	switch {
	case strings.Contains(category, "solution"):
		return "solution"
	case strings.Contains(category, "answer"):
		return "answer"
	case strings.Contains(category, "choice"):
		return "choices"
	case strings.Contains(category, "stem") ||
		strings.Contains(category, "subnum") ||
		strings.Contains(category, "fill") ||
		strings.Contains(category, "unit") ||
		strings.Contains(category, "axis") ||
		strings.Contains(category, "interval") ||
		strings.Contains(category, "latin") ||
		strings.Contains(category, "lim") ||
		strings.Contains(category, "condition") ||
		strings.Contains(category, "figure_before_problem_text") ||
		strings.Contains(category, "old_trig") ||
		strings.Contains(category, "text_halfwidth"):
		return "problem"
	default:
		return "global"
	}
}

func formatHitsJSONL(hits []hit) (string, error) {
	var out strings.Builder
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	for _, h := range hits {
		row := hitJSON{
			Category: h.category,
			Zone:     h.zone,
			Path:     filepath.ToSlash(h.path),
			Line:     h.line,
			Text:     h.text,
		}
		if row.Zone == "" {
			row.Zone = hitZone(row.Category)
		}
		if err := enc.Encode(row); err != nil {
			return "", err
		}
	}
	return out.String(), nil
}

func truncate(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "..."
}

func firstRune(s string) (rune, int) {
	for _, r := range s {
		return r, len(string(r))
	}
	return 0, 0
}

func firstRuneOrZero(s string) rune {
	for _, r := range s {
		return r
	}
	return 0
}

func beforeNonSpace(s string) rune {
	for len(s) > 0 {
		r, size := utf8.DecodeLastRuneInString(s)
		if !unicode.IsSpace(r) {
			return r
		}
		s = s[:len(s)-size]
	}
	return 0
}

func firstNonSpace(s string) rune {
	for _, r := range s {
		if !unicode.IsSpace(r) {
			return r
		}
	}
	return 0
}

func isLabelBoundary(r rune) bool {
	if r == 0 {
		return true
	}
	switch r {
	case '\n', ' ', '\t', '　', ':', '：', ';', '；', '.', '。', '?', '？', '!', '！', '、', '{':
		return true
	default:
		return false
	}
}

func isWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func isASCIISpace(b byte) bool {
	return b == ' ' || b == '\t'
}

func isASCIIDigitRune(r rune) bool {
	return r >= '0' && r <= '9'
}

func startsWithASCIIDigit(s string) bool {
	s = strings.TrimLeftFunc(s, unicode.IsSpace)
	return s != "" && s[0] >= '0' && s[0] <= '9'
}

func isASCIIWordRune(r rune) bool {
	return (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_'
}

func isLatin(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

func isCJK(r rune) bool {
	return r >= '\u4e00' && r <= '\u9fff'
}

func exitErr(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
