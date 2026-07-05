package main

import (
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type rewriteZone int

const (
	rewriteOther rewriteZone = iota
	rewriteStem
	rewriteSolution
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

type rewriteChange struct {
	kind   string
	path   string
	line   int
	before string
	after  string
}

var shanghaiChapterRe = regexp.MustCompile(`\\chapter\{([0-9]{4})年上海卷（秋(文|理)?）\}`)

var enableTitles bool
var enableLabels bool
var enableLatin bool
var enableTrig bool
var enablePunctuation bool
var enableQuadrantFill bool
var enableNegativeNumbers bool
var enableFillBlanks bool

func main() {
	root := flag.String("root", "content", "content root or a single TeX file")
	write := flag.Bool("write", false, "write changes to files")
	titles := flag.Bool("titles", true, "rewrite title-level normalizations")
	labels := flag.Bool("labels", true, "rewrite subproblem labels")
	latin := flag.Bool("latin", false, "rewrite naked Latin math tokens outside math mode")
	trig := flag.Bool("trig", true, "rewrite old trig symbols tg/ctg/arctg to tan/cot/arctan")
	punctuation := flag.Bool("punct", true, "rewrite Chinese prose punctuation outside math mode")
	quadrantFill := flag.Bool("quadrant-fill", true, "rewrite quadrant fill blanks into 第\\fillinblank{}象限")
	negativeNumbers := flag.Bool("negative-numbers", true, "rewrite bare negative numbers outside math mode")
	fillBlanks := flag.Bool("fill-blanks", true, "rewrite underline blanks to \\fillinblank{}")
	maxPrint := flag.Int("max", 120, "maximum changes to print")
	flag.Parse()
	enableTitles = *titles
	enableLabels = *labels
	enableLatin = *latin
	enableTrig = *trig
	enablePunctuation = *punctuation
	enableQuadrantFill = *quadrantFill
	enableNegativeNumbers = *negativeNumbers
	enableFillBlanks = *fillBlanks

	files, err := collectRewriteFiles(*root)
	if err != nil {
		exitRewriteErr(err)
	}

	backupRoot := ""
	var changes []rewriteChange
	var changedFiles []string
	for _, file := range files {
		originalBytes, err := os.ReadFile(file)
		if err != nil {
			exitRewriteErr(err)
		}
		original := string(originalBytes)
		rewritten, fileChanges := rewriteFile(file, original)
		if len(fileChanges) == 0 {
			continue
		}
		changes = append(changes, fileChanges...)
		changedFiles = append(changedFiles, file)
		if !*write {
			continue
		}
		if backupRoot == "" {
			backupRoot = filepath.Join("content_backup", time.Now().Format("20060102_150405")+"_tex_rewrite_state")
		}
		if err := backupOriginal(file, originalBytes, backupRoot); err != nil {
			exitRewriteErr(err)
		}
		if err := os.WriteFile(file, []byte(rewritten), 0644); err != nil {
			exitRewriteErr(err)
		}
	}

	sort.Strings(changedFiles)
	fmt.Printf("scanned_files=%d\n", len(files))
	fmt.Printf("changed_files=%d\n", len(changedFiles))
	fmt.Printf("changes=%d\n", len(changes))
	if *write && backupRoot != "" {
		fmt.Printf("backup_root=%s\n", backupRoot)
	}

	for i, change := range changes {
		if i >= *maxPrint {
			fmt.Printf("... %d more\n", len(changes)-i)
			break
		}
		fmt.Printf("%s:%d [%s]\n- %s\n+ %s\n", change.path, change.line, change.kind, trimLine(change.before), trimLine(change.after))
	}
}

func collectRewriteFiles(root string) ([]string, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		if filepath.Ext(root) == ".tex" {
			return []string{root}, nil
		}
		return nil, fmt.Errorf("%s is not a .tex file", root)
	}
	var files []string
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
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

func rewriteFile(path string, input string) (string, []rewriteChange) {
	lines := strings.SplitAfter(input, "\n")
	var out strings.Builder
	var changes []rewriteChange
	zone := rewriteOther
	mode := mathNone
	choiceArgsRemaining := 0
	customDisplayDepth := 0

	for i, lineWithNL := range lines {
		lineNo := i + 1
		line := strings.TrimSuffix(lineWithNL, "\n")
		suffix := ""
		if strings.HasSuffix(lineWithNL, "\n") {
			suffix = "\n"
		}

		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, `\chapter`) || strings.HasPrefix(trimmed, `\section`) {
			zone = rewriteOther
			mode = mathNone
		}
		if strings.HasPrefix(trimmed, `\begin{problem}`) || strings.HasPrefix(trimmed, `\problem`) {
			zone = rewriteStem
			mode = mathNone
		}
		if strings.HasPrefix(trimmed, `\begin{answer}`) || strings.HasPrefix(trimmed, `\answer{`) ||
			strings.HasPrefix(trimmed, `\begin{solution}`) || strings.HasPrefix(trimmed, `\solution{`) {
			zone = rewriteSolution
			mode = mathNone
		}

		skipLabelLatinRewrite := false
		if choiceArgsRemaining > 0 && strings.HasPrefix(trimmed, "{") {
			skipLabelLatinRewrite = true
			choiceArgsRemaining--
		}

		inCustomDisplay := customDisplayDepth > 0 || containsExamDisplayCommand(line)
		rewritten := line
		if enableFillBlanks {
			rewritten = rewriteUnderlineFillBlanks(rewritten)
			rewritten = rewriteFillBlankSpacing(rewritten)
		}
		if enableTrig {
			rewritten = rewriteOldTrigSymbols(rewritten)
		}
		if enableTitles {
			rewritten = rewriteShanghaiChapter(rewritten)
		}
		if inCustomDisplay {
			rewritten = normalizeCustomDisplayMathLine(rewritten, customDisplayDepth)
		} else if enableLabels && !skipLabelLatinRewrite {
			rewritten = rewriteCircledInlineLabels(rewritten, zone)
		}
		if !inCustomDisplay && (enableLabels || enableLatin || enablePunctuation || enableQuadrantFill || enableNegativeNumbers) {
			latinAllowed := enableLatin && !skipLabelLatinRewrite && latinRewriteAllowed(rewritten, zone)
			labelAllowed := enableLabels && !skipLabelLatinRewrite
			oldPunctuation := enablePunctuation
			if isLikelyTikzCommandLine(rewritten) {
				enablePunctuation = false
			}
			rewritten = rewriteLineOutsideMath(rewritten, &mode, labelAllowed, latinAllowed)
			enablePunctuation = oldPunctuation
		}
		if zone == rewriteStem && !inCustomDisplay && !skipLabelLatinRewrite {
			rewritten = rewriteInlineStemLists(rewritten)
		}

		if line != rewritten {
			changes = append(changes, rewriteChange{
				kind:   classifyChange(line, rewritten),
				path:   path,
				line:   lineNo,
				before: line,
				after:  rewritten,
			})
		}

		if strings.HasPrefix(strings.TrimSpace(rewritten), `\begin{solution}`) || strings.Contains(rewritten, `\solution{`) {
			zone = rewriteSolution
		}
		if strings.HasPrefix(strings.TrimSpace(rewritten), `\end{problem}`) ||
			strings.HasPrefix(strings.TrimSpace(rewritten), `\end{answer}`) ||
			strings.HasPrefix(strings.TrimSpace(rewritten), `\end{solution}`) {
			zone = rewriteOther
			mode = mathNone
		}
		if strings.HasPrefix(strings.TrimSpace(rewritten), `\choices`) {
			choiceArgsRemaining = 4
		}
		customDisplayDepth = updateExamDisplayDepth(rewritten, customDisplayDepth)
		out.WriteString(rewritten)
		out.WriteString(suffix)
	}

	rewrittenOutput := out.String()
	circleListOutput := rewriteCircleListTrailingQuestions(rewrittenOutput)
	if circleListOutput != rewrittenOutput {
		changes = append(changes, rewriteChange{
			kind:   "circlelist_trailing_question",
			path:   path,
			line:   1,
			before: "trailing question inside circlelist item",
			after:  "trailing question after circlelist",
		})
	}
	standaloneListOutput := rewriteStandaloneSubquestionBlocks(circleListOutput)
	if standaloneListOutput != circleListOutput {
		changes = append(changes, rewriteChange{
			kind:   "standalone_subquestion_block",
			path:   path,
			line:   1,
			before: "standalone （1）/（2） subquestion lines",
			after:  "enumerate subquestion block",
		})
	}
	movedOutput := rewriteProblemFigurePlacement(standaloneListOutput)
	if movedOutput != standaloneListOutput {
		changes = append(changes, rewriteChange{
			kind:   "problem_figure_placement",
			path:   path,
			line:   1,
			before: "condition figure before subquestions",
			after:  "condition figure after subquestions",
		})
	}
	return movedOutput, changes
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

func normalizeCustomDisplayMathLine(line string, depth int) string {
	start := 0
	if depth == 0 {
		start = indexExamDisplayCommand(line)
		if start < 0 {
			return line
		}
	}
	normalized := strings.NewReplacer(
		`\(`, ``,
		`\)`, ``,
		`，&`, `, &`,
		`,&`, `, &`,
		`，`, `,`,
	).Replace(line[start:])
	return line[:start] + normalized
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

func rewriteOldTrigSymbols(line string) string {
	replaced := strings.NewReplacer(
		`\operatorname{arcctg}x`, `\operatorname{arccot} x`,
		`\operatorname{arctg}x`, `\arctan x`,
		`\operatorname{arcig}x`, `\arctan x`,
		`\operatorname{arctgx}`, `\arctan x`,
		`\operatorname{arcigx}`, `\arctan x`,
		`\operatorname{ctg}x`, `\cot x`,
		`\operatorname{cig}x`, `\cot x`,
		`\operatorname{ctgx}`, `\cot x`,
		`\operatorname{cigx}`, `\cot x`,
		`\operatorname{tg}x`, `\tan x`,
		`\operatorname{ig}x`, `\tan x`,
		`\operatorname{tgx}`, `\tan x`,
		`\operatorname{igx}`, `\tan x`,
		`\operatorname{arcctg}`, `\operatorname{arccot}`,
		`\operatorname{arctg}`, `\arctan`,
		`\operatorname{arcig}`, `\arctan`,
		`\operatorname{ctg}`, `\cot`,
		`\operatorname{cig}`, `\cot`,
		`\operatorname{tg}`, `\tan`,
		`\operatorname{ig}`, `\tan`,
		`\mathrm{arcctg}x`, `\operatorname{arccot} x`,
		`\mathrm{arctg}x`, `\arctan x`,
		`\mathrm{arcig}x`, `\arctan x`,
		`\mathrm{ctg}x`, `\cot x`,
		`\mathrm{cig}x`, `\cot x`,
		`\mathrm{tg}x`, `\tan x`,
		`\mathrm{ig}x`, `\tan x`,
		`\mathrm{arcctg}`, `\operatorname{arccot}`,
		`\mathrm{arctg}`, `\arctan`,
		`\mathrm{arcig}`, `\arctan`,
		`\mathrm{ctg}`, `\cot`,
		`\mathrm{cig}`, `\cot`,
		`\mathrm{tg}`, `\tan`,
		`\mathrm{ig}`, `\tan`,
		`\text{arcctg}x`, `\operatorname{arccot} x`,
		`\text{arctg}x`, `\arctan x`,
		`\text{arcig}x`, `\arctan x`,
		`\text{ctg}x`, `\cot x`,
		`\text{cig}x`, `\cot x`,
		`\text{tg}x`, `\tan x`,
		`\text{ig}x`, `\tan x`,
		`\text{arcctg}`, `\operatorname{arccot}`,
		`\text{arctg}`, `\arctan`,
		`\text{arcig}`, `\arctan`,
		`\text{ctg}`, `\cot`,
		`\text{cig}`, `\cot`,
		`\text{tg}`, `\tan`,
		`\text{ig}`, `\tan`,
		`\arcctg`, `\operatorname{arccot}`,
		`\ctg`, `\cot`,
		`\cig`, `\cot`,
		`\tg`, `\tan`,
		`\ig`, `\tan`,
	).Replace(line)
	return spaceTrigCommandArgs(rewriteOldTrigWords(replaced))
}

func rewriteOldTrigWords(line string) string {
	var out strings.Builder
	for i := 0; i < len(line); {
		if line[i] == '\\' {
			size := texCommandSize(line[i:])
			out.WriteString(line[i : i+size])
			i += size
			continue
		}
		if isASCIIAlpha(line[i]) {
			start := i
			for i < len(line) && isASCIIAlpha(line[i]) {
				i++
			}
			token := line[start:i]
			if replacement, ok := rewriteOldTrigToken(token); ok {
				out.WriteString(replacement)
			} else {
				out.WriteString(token)
			}
			continue
		}
		r, size := utf8.DecodeRuneInString(line[i:])
		out.WriteRune(r)
		i += size
	}
	return out.String()
}

func rewriteOldTrigToken(token string) (string, bool) {
	if replacement := oldTrigTokenReplacement(token); replacement != "" {
		return replacement, true
	}
	for _, prefix := range []string{"arcctg", "arctg", "arcig", "ctg", "cig", "tg", "ig"} {
		if !strings.HasPrefix(token, prefix) {
			continue
		}
		arg := token[len(prefix):]
		if !isRewriteTrigArg(arg) {
			continue
		}
		if replacement := oldTrigTokenReplacement(prefix); replacement != "" {
			return replacement + " " + arg, true
		}
	}
	return "", false
}

func oldTrigTokenReplacement(token string) string {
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

func isRewriteTrigArg(arg string) bool {
	return len(arg) == 1 && isASCIIAlpha(arg[0])
}

func spaceTrigCommandArgs(line string) string {
	for _, command := range []string{`\operatorname{arccot}`, `\arctan`, `\tan`, `\cot`} {
		line = spaceCommandBeforeLetterArg(line, command)
	}
	return line
}

func spaceCommandBeforeLetterArg(line string, command string) string {
	var out strings.Builder
	for i := 0; i < len(line); {
		if strings.HasPrefix(line[i:], command) {
			if (command == `\tan` || command == `\cot`) &&
				i+len(command) < len(line) && line[i+len(command)] == 'h' {
				out.WriteString(command)
				i += len(command)
				continue
			}
			out.WriteString(command)
			i += len(command)
			if i < len(line) && isASCIIAlpha(line[i]) {
				out.WriteByte(' ')
			}
			continue
		}
		out.WriteByte(line[i])
		i++
	}
	return out.String()
}

func rewriteUnderlineFillBlanks(line string) string {
	line = regexp.MustCompile(`\\underline\{\\qquad\}`).ReplaceAllString(line, `\fillinblank{}`)
	line = regexp.MustCompile(`\\underline\{\\hspace\{[^{}]*\}\}`).ReplaceAllString(line, `\fillinblank{}`)
	return line
}

func rewriteFillBlankSpacing(line string) string {
	line = regexp.MustCompile(`\\hfill[ \t　]*(\\fillinblank\{\})`).ReplaceAllString(line, `$1`)
	line = regexp.MustCompile(`[ \t　]+(\\fillinblank\{\})`).ReplaceAllString(line, `$1`)
	return line
}

func rewriteShanghaiChapter(line string) string {
	return shanghaiChapterRe.ReplaceAllStringFunc(line, func(match string) string {
		parts := shanghaiChapterRe.FindStringSubmatch(match)
		if len(parts) < 3 {
			return match
		}
		year, err := strconv.Atoi(parts[1])
		if err != nil || year >= 2000 {
			return match
		}
		switch parts[2] {
		case "文":
			return `\chapter{` + parts[1] + `年上海卷（文）}`
		case "理":
			return `\chapter{` + parts[1] + `年上海卷（理）}`
		default:
			return `\chapter{` + parts[1] + `年上海卷}`
		}
	})
}

func rewriteCircledInlineLabels(line string, zone rewriteZone) string {
	if zone != rewriteSolution {
		return line
	}
	var out strings.Builder
	for i := 0; i < len(line); {
		if strings.HasPrefix(line[i:], `\(\circled{`) {
			end := i + len(`\(\circled{`)
			if end < len(line) {
				r, size := utf8.DecodeRuneInString(line[end:])
				closePos := end + size
				if label, ok := circledDigit(r); ok &&
					strings.HasPrefix(line[closePos:], `}\)`) &&
					isLabelBoundary(beforeNonSpace(line[:i])) {
					out.WriteString(label)
					i = closePos + len(`}\)`)
					continue
				}
			}
		}
		r, size := utf8.DecodeRuneInString(line[i:])
		out.WriteRune(r)
		i += size
	}
	return out.String()
}

func rewriteLineOutsideMath(line string, mode *mathMode, rewriteLabels bool, rewriteLatin bool) string {
	var out strings.Builder
	for i := 0; i < len(line); {
		if *mode != mathNone {
			next, ok := findMathEnd(line[i:], *mode)
			if !ok {
				out.WriteString(line[i:])
				return out.String()
			}
			out.WriteString(line[i : i+next])
			i += next
			*mode = mathNone
			continue
		}

		nextMath, nextMode, openingLen := findMathStart(line[i:])
		if nextMath == 0 {
			if openingLen <= 0 {
				return out.String()
			}
			out.WriteString(line[i : i+openingLen])
			i += openingLen
			*mode = nextMode
			continue
		}
		if nextMath > 0 {
			segment := line[i : i+nextMath]
			out.WriteString(rewriteTextSegment(segment, out.String(), rewriteLabels, rewriteLatin))
			i += nextMath
			continue
		}
		out.WriteString(rewriteTextSegment(line[i:], out.String(), rewriteLabels, rewriteLatin))
		return out.String()
	}
	return out.String()
}

func rewriteTextSegment(segment string, prior string, rewriteLabels bool, rewriteLatin bool) string {
	if enableQuadrantFill {
		segment = rewriteQuadrantFillSegment(segment)
	}
	var out strings.Builder
	for i := 0; i < len(segment); {
		if segment[i] == '%' && !isEscaped(segment, i) {
			out.WriteString(segment[i:])
			return out.String()
		}
		if segment[i] == '\\' {
			size := texCommandSize(segment[i:])
			out.WriteString(segment[i : i+size])
			i += size
			continue
		}
		if enablePunctuation && segment[i] == ',' && shouldRewriteTextComma(prior+out.String(), segment[i+1:]) {
			out.WriteRune('，')
			i++
			for i < len(segment) && (segment[i] == ' ' || segment[i] == '\t') {
				i++
			}
			continue
		}
		if enablePunctuation && (segment[i] == ':' || segment[i] == ';') &&
			!(segment[i] == ':' && unicode.IsDigit(beforeNonSpace(prior+out.String())) && unicode.IsDigit(firstNonSpace(segment[i+1:]))) &&
			shouldRewriteTextHalfwidthPunct(prior+out.String(), segment[i+1:]) {
			if segment[i] == ':' {
				out.WriteRune('：')
			} else {
				out.WriteRune('；')
			}
			i++
			for i < len(segment) && (segment[i] == ' ' || segment[i] == '\t') {
				i++
			}
			continue
		}
		if enableNegativeNumbers {
			token, size, ok := readBareNegativeNumber(segment[i:])
			if ok && canRewriteBareNegativeNumber(prior+out.String(), segment[i+size:]) {
				out.WriteString(`\(`)
				out.WriteString(token)
				out.WriteString(`\)`)
				i += size
				continue
			}
		}
		label, size, kind, ok := readLabelCandidate(segment[i:])
		if rewriteLabels && ok && canRewriteLabel(kind, prior+out.String(), segment[i+size:]) {
			out.WriteString(label)
			i += size
			continue
		}
		if rewriteLatin {
			token, size, ok := readLatinMathToken(segment[i:])
			if ok && canRewriteLatin(prior+out.String(), segment[i+size:], token) {
				out.WriteString(`\(`)
				out.WriteString(token)
				if equalSize, ok := readEqualsTail(segment[i+size:]); ok {
					out.WriteString(`=`)
					out.WriteString(`\)`)
					i += size + equalSize
					continue
				}
				out.WriteString(`\)`)
				i += size
				continue
			}
		}
		r, size := utf8.DecodeRuneInString(segment[i:])
		out.WriteRune(r)
		i += size
	}
	return out.String()
}

var quadrantFillPatterns = []*regexp.Regexp{
	regexp.MustCompile(`第[ \t　]*(?:几[ \t　]*)?象限[ \t　]*(\\fillinblank\{\})`),
	regexp.MustCompile(`第[ \t　]*(\\fillinblank\{\})[ \t　]*象限`),
}

func rewriteQuadrantFillSegment(segment string) string {
	head, tail := splitAtComment(segment)
	for _, pattern := range quadrantFillPatterns {
		head = pattern.ReplaceAllString(head, `第${1}象限`)
	}
	return head + tail
}

func rewriteInlineStemLists(line string) string {
	if rewritten, ok := rewriteInlineSubquestionList(line); ok {
		return rewritten
	}
	if rewritten, ok := rewriteInlineConditionList(line); ok {
		return rewritten
	}
	return line
}

func rewriteStandaloneSubquestionBlocks(input string) string {
	lines := strings.SplitAfter(input, "\n")
	var out strings.Builder
	inProblem := false
	listDepth := 0
	for i := 0; i < len(lines); {
		line, suffix := splitRewriteLineEnding(lines[i])
		trimmed := strings.TrimSpace(line)
		if startsRewriteProblem(trimmed) {
			inProblem = true
			listDepth = 0
		}
		if inProblem {
			if items, next, ok := collectStandaloneSubquestionBlock(lines, i); ok {
				out.WriteString(`\begin{enumerate}[label={（\arabic*）},itemsep=0.2em]`)
				out.WriteString("\n")
				for _, item := range items {
					out.WriteString(`\item `)
					out.WriteString(item)
					out.WriteString("\n")
				}
				out.WriteString(`\end{enumerate}`)
				if next < len(lines) {
					out.WriteString("\n")
				}
				i = next
				continue
			}
		}
		out.WriteString(line)
		out.WriteString(suffix)
		listDepth = updateRewriteListDepth(trimmed, listDepth)
		if endsRewriteProblem(trimmed) {
			inProblem = false
			listDepth = 0
		}
		i++
	}
	return out.String()
}

func collectStandaloneSubquestionBlock(lines []string, start int) ([]string, int, bool) {
	var items []string
	expected := 1
	i := start
	for i < len(lines) {
		line, _ := splitRewriteLineEnding(lines[i])
		trimmed := strings.TrimSpace(line)
		num, item, ok := parseStandaloneSubquestionLine(trimmed)
		if !ok || num != expected {
			break
		}
		items = append(items, item)
		i++
		for i < len(lines) {
			nextLine, _ := splitRewriteLineEnding(lines[i])
			if strings.TrimSpace(nextLine) != "" {
				break
			}
			i++
		}
		expected++
	}
	if len(items) < 2 {
		return nil, start, false
	}
	return items, i, true
}

func parseStandaloneSubquestionLine(trimmed string) (int, string, bool) {
	trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, `\qquad`))
	trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, `\quad`))
	if !strings.HasPrefix(trimmed, "（") {
		return 0, "", false
	}
	end := strings.Index(trimmed, "）")
	if end < 0 {
		return 0, "", false
	}
	inner := strings.TrimSpace(trimmed[len("（"):end])
	if inner == "" || len(inner) > 2 {
		return 0, "", false
	}
	num, err := strconv.Atoi(inner)
	if err != nil || num < 1 || num > 9 {
		return 0, "", false
	}
	item := strings.TrimSpace(trimmed[end+len("）"):])
	if item == "" {
		return 0, "", false
	}
	return num, item, true
}

func splitRewriteLineEnding(lineWithNL string) (string, string) {
	if strings.HasSuffix(lineWithNL, "\n") {
		return strings.TrimSuffix(lineWithNL, "\n"), "\n"
	}
	return lineWithNL, ""
}

func startsRewriteProblem(trimmed string) bool {
	return strings.HasPrefix(trimmed, `\begin{problem}`) || strings.HasPrefix(trimmed, `\problem`)
}

func endsRewriteProblem(trimmed string) bool {
	return strings.HasPrefix(trimmed, `\end{problem}`) ||
		strings.HasPrefix(trimmed, `\begin{answer}`) ||
		strings.HasPrefix(trimmed, `\answer{`) ||
		strings.HasPrefix(trimmed, `\begin{solution}`) ||
		strings.HasPrefix(trimmed, `\solution{`)
}

func updateRewriteListDepth(trimmed string, depth int) int {
	if strings.HasPrefix(trimmed, `\begin{enumerate}`) || strings.HasPrefix(trimmed, `\begin{circlelist}`) {
		depth++
	}
	if strings.HasPrefix(trimmed, `\end{enumerate}`) || strings.HasPrefix(trimmed, `\end{circlelist}`) {
		depth--
		if depth < 0 {
			return 0
		}
	}
	return depth
}

type inlineListMarker struct {
	start int
	end   int
	num   int
}

func rewriteInlineSubquestionList(line string) (string, bool) {
	if strings.Contains(line, `\begin{enumerate}`) ||
		strings.Contains(line, `\begin{circlelist}`) ||
		strings.Contains(line, `\choices`) ||
		strings.Contains(line, `\choiceentry`) ||
		strings.Contains(line, `\item`) {
		return line, false
	}
	markers := collectOrderedMarkersOutsideMath(line)
	markers = leadingSequentialMarkers(markers)
	if !hasSequentialMarkers(markers) || !hasSubquestionCue(line, markers) {
		return line, false
	}
	return buildEnumerateList(line, markers), true
}

func rewriteInlineConditionList(line string) (string, bool) {
	if strings.Contains(line, `\begin{circlelist}`) ||
		strings.Contains(line, `\begin{enumerate}`) ||
		strings.Contains(line, `\choiceentry`) ||
		strings.Contains(line, `\item`) {
		return line, false
	}
	markers := collectCircledMarkersOutsideMath(line)
	circledCount := len(markers)
	if len(markers) < 2 && hasConditionCue(stripInlineMathForRewrite(line)) {
		markers = collectOrderedMarkersOutsideMath(line)
	}
	markers = leadingSequentialMarkers(markers)
	if !hasSequentialMarkers(markers) {
		return line, false
	}
	plain := stripInlineMathForRewrite(line)
	prefix := strings.TrimSpace(line[:markers[0].start])
	if circledCount >= 2 {
		if !hasConditionCue(plain) && !hasCircledListIntro(prefix) {
			return line, false
		}
	} else if !hasConditionCue(plain) {
		return line, false
	}
	return buildCircleList(line, markers), true
}

func buildEnumerateList(line string, markers []inlineListMarker) string {
	prefix := strings.TrimRightFunc(line[:markers[0].start], unicode.IsSpace)
	items, _ := listItemsAndSuffix(line, markers, false)
	var parts []string
	if prefix != "" {
		parts = append(parts, prefix)
	}
	parts = append(parts, `\begin{enumerate}[label={（\arabic*）},itemsep=0.2em]`)
	for _, item := range items {
		parts = append(parts, `\item `+item)
	}
	parts = append(parts, `\end{enumerate}`)
	return strings.Join(parts, "\n")
}

func buildCircleList(line string, markers []inlineListMarker) string {
	prefix := strings.TrimRightFunc(line[:markers[0].start], unicode.IsSpace)
	items, suffix := listItemsAndSuffix(line, markers, true)
	var parts []string
	if prefix != "" {
		parts = append(parts, prefix)
	}
	parts = append(parts, `\begin{circlelist}`)
	for _, item := range items {
		parts = append(parts, `\item `+item)
	}
	parts = append(parts, `\end{circlelist}`)
	if suffix != "" {
		parts = append(parts, suffix)
	}
	return strings.Join(parts, "\n")
}

func listItemsAndSuffix(line string, markers []inlineListMarker, splitFinalQuestion bool) ([]string, string) {
	items := make([]string, 0, len(markers))
	suffix := ""
	for i, marker := range markers {
		end := len(line)
		if i+1 < len(markers) {
			end = markers[i+1].start
		}
		item := strings.TrimSpace(line[marker.end:end])
		if splitFinalQuestion && i == len(markers)-1 {
			var rest string
			item, rest = splitConditionTrailingQuestion(item)
			suffix = rest
		}
		items = append(items, item)
	}
	return items, suffix
}

func splitConditionTrailingQuestion(item string) (string, string) {
	if !strings.Contains(item, `（\quad）`) && !strings.Contains(item, `(\quad)`) &&
		!strings.Contains(item, `\fillinblank{}`) && !hasConditionTrailingQuestionCue(item) {
		return strings.TrimSpace(item), ""
	}
	type splitPattern struct {
		needle        string
		keepInBodyLen int
	}
	patterns := []splitPattern{
		{". 则", len(". ")},
		{"。则", len("。")},
		{". 那么", len(". ")},
		{"。那么", len("。")},
		{". 记", len(". ")},
		{"。记", len("。")},
		{". 若", len(". ")},
		{"。若", len("。")},
		{". 其中", len(". ")},
		{"。其中", len("。")},
		{"，则", len("，")},
		{"，那么", len("，")},
		{"；则", len("；")},
		{"; 则", len("; ")},
		{"；记", len("；")},
		{"; 记", len("; ")},
		{". 求", len(". ")},
		{"。求", len("。")},
		{". 问", len(". ")},
		{"。问", len("。")},
		{" 中，", 0},
		{"中，", 0},
		{" 那么", len(" ")},
		{" 则", len(" ")},
	}
	best := -1
	bestPattern := splitPattern{}
	for _, pattern := range patterns {
		pos := strings.Index(item, pattern.needle)
		if pos < 0 {
			continue
		}
		if best < 0 || pos < best {
			best = pos
			bestPattern = pattern
		}
	}
	if best < 0 {
		return strings.TrimSpace(item), ""
	}
	bodyEnd := best + bestPattern.keepInBodyLen
	return strings.TrimSpace(item[:bodyEnd]), strings.TrimSpace(item[bodyEnd:])
}

func hasConditionTrailingQuestionCue(item string) bool {
	for _, cue := range []string{
		". 求", "。求", ". 问", "。问", ". 那么", "。那么", "，那么", ". 则", "。则",
		". 记", "。记", "；记", "; 记", ". 若", "。若", ". 其中", "。其中", " 中，", "中，",
	} {
		if strings.Contains(item, cue) {
			return true
		}
	}
	return false
}

func hasSequentialMarkers(markers []inlineListMarker) bool {
	if len(markers) < 2 || markers[0].num != 1 {
		return false
	}
	for i, marker := range markers {
		if marker.num != i+1 {
			return false
		}
	}
	return true
}

func leadingSequentialMarkers(markers []inlineListMarker) []inlineListMarker {
	if len(markers) == 0 || markers[0].num != 1 {
		return markers
	}
	end := 1
	for end < len(markers) && markers[end].num == end+1 {
		end++
	}
	return markers[:end]
}

func hasSubquestionCue(line string, markers []inlineListMarker) bool {
	prefix := strings.TrimSpace(line[:markers[0].start])
	for _, cue := range []string{"求", "证明", "求证", "写出", "计算", "判断", "作", "问", "试问", "当", "若", "设", "在", "中", "如果", "为了", "完成", "用", "通过", "至少", "分别", "讨论", "根据", "假设", "取", "将", "记", "试", "研究", "说明", "估计", "没有", "每个", "每", "是否", "解", "请"} {
		if strings.HasSuffix(prefix, cue) || strings.HasSuffix(prefix, cue+"：") || strings.HasSuffix(prefix, cue+":") {
			return true
		}
		for i, marker := range markers {
			end := len(line)
			if i+1 < len(markers) {
				end = markers[i+1].start
			}
			item := strings.TrimSpace(line[marker.end:end])
			if strings.HasPrefix(item, cue) || strings.Contains(item, `\fillinblank{}`) {
				return true
			}
		}
	}
	return false
}

func collectOrderedMarkersOutsideMath(line string) []inlineListMarker {
	var markers []inlineListMarker
	scanOutsideMathRanges(line, func(start int, end int) {
		for i := start; i < end; {
			num, size, ok := readOrderedListMarker(line[i:end])
			if ok {
				if isASCIIDigit(line[i]) && !isLabelBoundary(beforeNonSpace(line[:i])) {
					_, runeSize := utf8.DecodeRuneInString(line[i:end])
					i += runeSize
					continue
				}
				markers = append(markers, inlineListMarker{start: i, end: i + size, num: num})
				i += size
				continue
			}
			_, runeSize := utf8.DecodeRuneInString(line[i:end])
			i += runeSize
		}
	})
	return markers
}

func collectCircledMarkersOutsideMath(line string) []inlineListMarker {
	var markers []inlineListMarker
	scanOutsideMathRanges(line, func(start int, end int) {
		for i := start; i < end; {
			num, size, ok := readCircledListMarker(line[i:end])
			if ok {
				markers = append(markers, inlineListMarker{start: i, end: i + size, num: num})
				i += size
				continue
			}
			_, runeSize := utf8.DecodeRuneInString(line[i:end])
			i += runeSize
		}
	})
	return markers
}

func scanOutsideMathRanges(line string, onRange func(start int, end int)) {
	mode := mathNone
	for i := 0; i < len(line); {
		if mode != mathNone {
			next, ok := findMathEnd(line[i:], mode)
			if !ok {
				return
			}
			i += next
			mode = mathNone
			continue
		}
		nextMath, nextMode, openingLen := findMathStart(line[i:])
		if nextMath == 0 {
			if openingLen <= 0 {
				return
			}
			i += openingLen
			mode = nextMode
			continue
		}
		if nextMath > 0 {
			onRange(i, i+nextMath)
			i += nextMath
			continue
		}
		onRange(i, len(line))
		return
	}
}

func readOrderedListMarker(s string) (int, int, bool) {
	if strings.HasPrefix(s, "（") {
		if num, size, ok := readDigitsBeforeClose(s[len("（"):], "）"); ok {
			if num < 1 {
				return 0, 0, false
			}
			return num, len("（") + size + len("）"), true
		}
	}
	if strings.HasPrefix(s, "(") {
		if num, size, ok := readDigitsBeforeClose(s[1:], ")"); ok {
			if num < 1 {
				return 0, 0, false
			}
			return num, 1 + size + 1, true
		}
	}
	if len(s) >= 2 && isASCIIDigit(s[0]) {
		i := 1
		for i < len(s) && isASCIIDigit(s[i]) {
			i++
		}
		if strings.HasPrefix(s[i:], "）") {
			num, err := strconv.Atoi(s[:i])
			if err == nil && num < 1 {
				return 0, 0, false
			}
			return num, i + len("）"), err == nil
		}
		if strings.HasPrefix(s[i:], ")") {
			num, err := strconv.Atoi(s[:i])
			if err == nil && num < 1 {
				return 0, 0, false
			}
			return num, i + 1, err == nil
		}
	}
	return 0, 0, false
}

func readDigitsBeforeClose(s string, close string) (int, int, bool) {
	i := 0
	for i < len(s) && isASCIIDigit(s[i]) {
		i++
	}
	if i == 0 || !strings.HasPrefix(s[i:], close) {
		return 0, 0, false
	}
	num, err := strconv.Atoi(s[:i])
	return num, i, err == nil
}

func readCircledListMarker(s string) (int, int, bool) {
	if strings.HasPrefix(s, `\circled{`) {
		start := len(`\circled{`)
		i := start
		for i < len(s) && isASCIIDigit(s[i]) {
			i++
		}
		if i > start && i < len(s) && s[i] == '}' {
			num, err := strconv.Atoi(s[start:i])
			return num, i + 1, err == nil
		}
	}
	r, size := utf8.DecodeRuneInString(s)
	switch r {
	case '①':
		return 1, size, true
	case '②':
		return 2, size, true
	case '③':
		return 3, size, true
	case '④':
		return 4, size, true
	case '⑤':
		return 5, size, true
	default:
		return 0, 0, false
	}
}

func stripInlineMathForRewrite(line string) string {
	var out strings.Builder
	scanOutsideMathRanges(line, func(start int, end int) {
		out.WriteString(line[start:end])
	})
	return out.String()
}

func splitAtComment(s string) (string, string) {
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && !isEscaped(s, i) {
			return s[:i], s[i:]
		}
	}
	return s, ""
}

func hasConditionCue(s string) bool {
	for _, cue := range []string{"下列命题", "下列条件", "下列结论", "下列说法", "以下命题", "以下条件", "以下结论", "有下列", "有以下", "有如下", "满足：", "满足:", "满足下列", "满足以下", "给出下列", "给出以下", "给出如下"} {
		if strings.Contains(s, cue) {
			return true
		}
	}
	return false
}

func hasCircledListIntro(prefix string) bool {
	if strings.Contains(prefix, "编号为") || strings.Contains(prefix, "记为") || strings.Contains(prefix, "表示为") {
		return false
	}
	return strings.HasSuffix(prefix, "：") || strings.HasSuffix(prefix, ":")
}

func shouldRewriteTextHalfwidthPunct(prior string, after string) bool {
	trimmedPrior := strings.TrimRightFunc(prior, unicode.IsSpace)
	if inLatexOptionList(trimmedPrior) || inLikelyFilePathArgument(trimmedPrior) {
		return false
	}
	prev := beforeNonSpace(prior)
	next := firstNonSpace(after)
	if prev == 0 || next == 0 {
		return false
	}
	trimmedAfter := strings.TrimLeftFunc(after, unicode.IsSpace)
	if prev == '\\' || (next == '\\' && !strings.HasPrefix(trimmedAfter, `\circled{`)) {
		return false
	}
	if containsHan(lastRunes(prior, 12)) || containsHan(firstRunes(after, 12)) {
		return true
	}
	if strings.HasSuffix(trimmedPrior, `\)`) || strings.HasPrefix(trimmedAfter, `\(`) {
		return true
	}
	return isCJKPunctuation(prev) || isCJKPunctuation(next)
}

func shouldRewriteTextComma(prior string, after string) bool {
	trimmedPrior := strings.TrimRightFunc(prior, unicode.IsSpace)
	trimmedAfter := strings.TrimLeftFunc(after, unicode.IsSpace)
	if inLatexOptionList(trimmedPrior) || inLikelyFilePathArgument(trimmedPrior) {
		return false
	}
	if trimmedAfter == "" {
		return strings.HasSuffix(trimmedPrior, `\)`) || isHan(prevLastRune(trimmedPrior)) || isCJKPunctuation(prevLastRune(trimmedPrior))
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
	return isChinesePunctuationContext(prev, next) || containsHan(lastRunes(prior, 10)) || containsHan(firstRunes(after, 10))
}

func inLatexOptionList(prior string) bool {
	open := strings.LastIndex(prior, "[")
	close := strings.LastIndex(prior, "]")
	if open < 0 || open < close {
		return false
	}
	optionPrefix := prior[open+1:]
	return strings.Contains(optionPrefix, "=")
}

func inLikelyFilePathArgument(prior string) bool {
	open := strings.LastIndex(prior, "{")
	close := strings.LastIndex(prior, "}")
	if open < 0 || open < close {
		return false
	}
	argPrefix := prior[open+1:]
	return strings.Contains(argPrefix, "/") || strings.Contains(argPrefix, `\jobname`)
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

func canRewriteBareNegativeNumber(prior string, after string) bool {
	if strings.HasSuffix(strings.TrimRightFunc(prior, unicode.IsSpace), `\zihao{`) {
		return false
	}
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

func prevLastRune(s string) rune {
	if s == "" {
		return 0
	}
	r, _ := utf8.DecodeLastRuneInString(s)
	return r
}

func isChinesePunctuationContext(prev rune, next rune) bool {
	return isHan(prev) || isHan(next) || isCJKPunctuation(prev) || isCJKPunctuation(next)
}

func containsHan(s string) bool {
	for _, r := range s {
		if isHan(r) {
			return true
		}
	}
	return false
}

func isHan(r rune) bool {
	return unicode.In(r, unicode.Han)
}

func isCJKPunctuation(r rune) bool {
	switch r {
	case '，', '。', '；', '：', '、', '？', '！', '（', '）', '《', '》', '“', '”':
		return true
	default:
		return false
	}
}

func readEqualsTail(s string) (int, bool) {
	i := 0
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		if !unicode.IsSpace(r) {
			break
		}
		i += size
	}
	if i >= len(s) || s[i] != '=' {
		return 0, false
	}
	i++
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		if !unicode.IsSpace(r) {
			break
		}
		i += size
	}
	return i, true
}

func isEscaped(s string, pos int) bool {
	backslashes := 0
	for i := pos - 1; i >= 0 && s[i] == '\\'; i-- {
		backslashes++
	}
	return backslashes%2 == 1
}

func latinRewriteAllowed(line string, zone rewriteZone) bool {
	if zone == rewriteOther {
		return false
	}
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return false
	}
	if strings.HasPrefix(trimmed, `%`) {
		return false
	}
	for _, prefix := range []string{
		`\bitmap`, `\repaint`, `\includegraphics`, `\choices`, `\choiceentry`,
		`\answer`, `\section`, `\chapter`, `\begin`, `\end`, `\item`,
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

func isLikelyTikzCommandLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	for _, prefix := range []string{
		`\draw`, `\node`, `\coordinate`, `\path`, `\fill`, `\filldraw`,
		`\foreach`, `\addplot`, `\tkz`, `\ps`, `\clip`, `\shade`,
	} {
		if strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}
	return strings.Contains(trimmed, `\begin{tikzpicture}`) || strings.Contains(trimmed, `\end{tikzpicture}`)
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

func canRewriteLatin(prior string, after string, token string) bool {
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
	if isSingleChoiceLetter(token) && (prev == '(' || prev == '（' || nextNonSpace == ')' || nextNonSpace == '）' || nextNonSpace == '.' || nextNonSpace == '．') {
		return false
	}
	if ((prev == '-' || prev == '+') || (nextNonSpace == '-' || nextNonSpace == '+')) && !isHyphenatedGeometryToken(token) {
		return false
	}
	switch nextNonSpace {
	case '<', '>', '^', '_':
		return false
	}
	trimmedAfter := strings.TrimLeftFunc(after, unicode.IsSpace)
	if strings.HasPrefix(trimmedAfter, "(") || strings.HasPrefix(trimmedAfter, "（") {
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

func isHyphenatedGeometryToken(token string) bool {
	hasUpper := false
	for i := 0; i < len(token); i++ {
		if token[i] >= 'A' && token[i] <= 'Z' {
			hasUpper = true
			continue
		}
		if isASCIIDigit(token[i]) || token[i] == '_' || token[i] == '\'' {
			continue
		}
		return false
	}
	return hasUpper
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

func readLabelCandidate(s string) (string, int, string, bool) {
	if len(s) == 0 {
		return "", 0, "", false
	}
	for _, p := range []struct {
		open  string
		close string
	}{
		{"(", ")"},
		{"（", "）"},
	} {
		if !strings.HasPrefix(s, p.open) {
			continue
		}
		innerStart := len(p.open)
		end := strings.Index(s[innerStart:], p.close)
		if end < 0 {
			continue
		}
		inner := s[innerStart : innerStart+end]
		label, ok := normalizeLabelInner(inner)
		if !ok {
			continue
		}
		return label, innerStart + end + len(p.close), "paren", true
	}

	for _, p := range []struct {
		raw   string
		label string
	}{
		{"1）、", "（1）"}, {"2）、", "（2）"}, {"3）、", "（3）"}, {"4）、", "（4）"}, {"5）、", "（5）"},
		{"1)、", "（1）"}, {"2)、", "（2）"}, {"3)、", "（3）"}, {"4)、", "（4）"}, {"5)、", "（5）"},
		{"1）", "（1）"}, {"2）", "（2）"}, {"3）", "（3）"}, {"4）", "（4）"}, {"5）", "（5）"},
		{"i)", "（1）"}, {"ii)", "（2）"}, {"iii)", "（3）"}, {"iv)", "（4）"}, {"v)", "（5）"},
		{"I)", "（1）"}, {"II)", "（2）"}, {"III)", "（3）"}, {"IV)", "（4）"}, {"V)", "（5）"},
	} {
		if strings.HasPrefix(s, p.raw) {
			return p.label, len(p.raw), "raw", true
		}
	}

	r, size := utf8.DecodeRuneInString(s)
	if label, ok := circledDigit(r); ok {
		return label, size, "circled", true
	}
	return "", 0, "", false
}

func normalizeLabelInner(inner string) (string, bool) {
	switch strings.TrimSpace(inner) {
	case "1":
		return "（1）", true
	case "2":
		return "（2）", true
	case "3":
		return "（3）", true
	case "4":
		return "（4）", true
	case "5":
		return "（5）", true
	case "a", "A":
		return "（1）", true
	case "b", "B":
		return "（2）", true
	case "c", "C":
		return "（3）", true
	case "d", "D":
		return "（4）", true
	case "e", "E":
		return "（5）", true
	case "i", "I", "Ⅰ":
		return "（1）", true
	case "ii", "II", "Ⅱ":
		return "（2）", true
	case "iii", "III", "Ⅲ":
		return "（3）", true
	case "iv", "IV", "Ⅳ":
		return "（4）", true
	case "v", "V", "Ⅴ":
		return "（5）", true
	}
	return "", false
}

func circledDigit(r rune) (string, bool) {
	switch r {
	case '①':
		return "（1）", true
	case '②':
		return "（2）", true
	case '③':
		return "（3）", true
	case '④':
		return "（4）", true
	case '⑤':
		return "（5）", true
	}
	return "", false
}

func canRewriteLabel(kind string, prior string, after string) bool {
	if kind == "circled" {
		return false
	}
	if !strings.HasSuffix(strings.TrimSpace(prior), `\problem`) {
		switch kind {
		case "paren":
			prev := previousRune(prior)
			if prev == ',' || prev == '，' {
				return false
			}
			if !isLabelBoundary(prev) && !unicode.IsSpace(prev) {
				return false
			}
		default:
			prev := beforeNonSpace(prior)
			if (prev == '.' || prev == '．') && !endsWithSpace(prior) {
				return false
			}
			if !isLabelBoundary(prev) {
				return false
			}
		}
	}
	next := firstNonSpace(after)
	if next == 0 {
		return true
	}
	return next != ')' && next != '）' && next != ','
}

func endsWithSpace(s string) bool {
	if s == "" {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(s)
	return unicode.IsSpace(r)
}

func previousRune(s string) rune {
	if s == "" {
		return 0
	}
	r, _ := utf8.DecodeLastRuneInString(s)
	return r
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

func firstRuneOrZero(s string) rune {
	for _, r := range s {
		return r
	}
	return 0
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func isASCIIWordRune(r rune) bool {
	return (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_'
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

func rewriteCircleListTrailingQuestions(input string) string {
	lines := strings.SplitAfter(input, "\n")
	insertAfter := map[int][]string{}
	changed := false
	for i := 0; i < len(lines); i++ {
		if !strings.HasPrefix(strings.TrimSpace(lines[i]), `\begin{circlelist}`) {
			continue
		}
		end := i + 1
		for end < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[end]), `\end{circlelist}`) {
			end++
		}
		if end >= len(lines) {
			continue
		}
		for j := i + 1; j < end; j++ {
			lineNoNL, nl := trimTrailingNewline(lines[j])
			indentLen := len(lineNoNL) - len(strings.TrimLeft(lineNoNL, " \t"))
			indent := lineNoNL[:indentLen]
			trimmed := strings.TrimSpace(lineNoNL)
			if !strings.HasPrefix(trimmed, `\item `) {
				continue
			}
			item := strings.TrimSpace(strings.TrimPrefix(trimmed, `\item `))
			body, suffix := splitConditionTrailingQuestion(item)
			if suffix == "" {
				continue
			}
			lines[j] = indent + `\item ` + body + nl
			insertAfter[end] = append(insertAfter[end], indent+suffix+nl)
			changed = true
		}
		i = end
	}
	if !changed {
		return input
	}
	var out strings.Builder
	for i, line := range lines {
		out.WriteString(line)
		for _, extra := range insertAfter[i] {
			out.WriteString(extra)
		}
	}
	return out.String()
}

func trimTrailingNewline(line string) (string, string) {
	if strings.HasSuffix(line, "\n") {
		return strings.TrimSuffix(line, "\n"), "\n"
	}
	return line, ""
}

func rewriteProblemFigurePlacement(input string) string {
	lines := strings.SplitAfter(input, "\n")
	var out []string
	changed := false
	for i := 0; i < len(lines); {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, `\begin{problem}`) {
			end := i + 1
			for end < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[end]), `\end{problem}`) {
				end++
			}
			if end < len(lines) {
				end++
			}
			block, ok := rewriteProblemFigureBlock(lines[i:end])
			if ok {
				changed = true
			}
			out = append(out, block...)
			i = end
			continue
		}
		if isProblemCommandLine(trimmed) {
			end := i + 1
			for end < len(lines) && !isProblemCommandBoundary(strings.TrimSpace(lines[end])) {
				end++
			}
			block, ok := rewriteProblemFigureBlock(lines[i:end])
			if ok {
				changed = true
			}
			out = append(out, block...)
			i = end
			continue
		}
		out = append(out, lines[i])
		i++
	}
	if !changed {
		return input
	}
	return strings.Join(out, "")
}

func isProblemCommandLine(trimmed string) bool {
	return trimmed == `\problem` || strings.HasPrefix(trimmed, `\problem `)
}

func isProblemCommandBoundary(trimmed string) bool {
	return isProblemCommandLine(trimmed) ||
		strings.HasPrefix(trimmed, `\begin{problem}`) ||
		strings.HasPrefix(trimmed, `\section`) ||
		strings.HasPrefix(trimmed, `\chapter`) ||
		strings.HasPrefix(trimmed, `\begin{answer}`) ||
		strings.HasPrefix(trimmed, `\answer{`) ||
		strings.HasPrefix(trimmed, `\begin{solution}`) ||
		strings.HasPrefix(trimmed, `\solution{`)
}

func rewriteProblemFigureBlock(block []string) ([]string, bool) {
	firstEnumerate := -1
	firstChoices := -1
	for i, line := range block {
		trimmed := strings.TrimSpace(line)
		if firstEnumerate < 0 && strings.HasPrefix(trimmed, `\begin{enumerate}`) {
			firstEnumerate = i
		}
		if firstChoices < 0 && strings.HasPrefix(trimmed, `\choices`) {
			firstChoices = i
		}
	}
	if firstEnumerate >= 0 && firstChoices >= 0 && firstChoices < firstEnumerate {
		return block, false
	}

	var kept []string
	var moved [][]string
	sawText := false
	for i := 0; i < len(block); {
		moveBeforeEnumerate := firstEnumerate >= 0 && i < firstEnumerate
		moveLeadingFigure := firstEnumerate < 0 && !sawText
		if moveBeforeEnumerate || moveLeadingFigure {
			if end, ok := figureBlockEnd(block, i); ok {
				moved = append(moved, append([]string(nil), block[i:end]...))
				i = end
				for i < len(block) && isBlankLine(block[i]) && len(kept) > 0 && isBlankLine(kept[len(kept)-1]) {
					i++
				}
				continue
			}
		}
		if !sawText && !isBlankLine(block[i]) && !isProblemStructuralLine(block[i]) {
			sawText = true
		}
		kept = append(kept, block[i])
		i++
	}
	if len(moved) == 0 {
		return block, false
	}

	insert := len(kept)
	for i, line := range kept {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, `\choices`) ||
			strings.HasPrefix(trimmed, `\begin{answer}`) || strings.HasPrefix(trimmed, `\answer{`) ||
			strings.HasPrefix(trimmed, `\begin{solution}`) || strings.HasPrefix(trimmed, `\solution{`) ||
			strings.HasPrefix(trimmed, `\end{problem}`) {
			insert = i
			break
		}
	}

	var out []string
	out = append(out, kept[:insert]...)
	if len(out) > 0 && !isBlankLine(out[len(out)-1]) {
		out = append(out, "\n")
	}
	for i, block := range moved {
		if i > 0 && len(out) > 0 && !isBlankLine(out[len(out)-1]) {
			out = append(out, "\n")
		}
		out = append(out, block...)
	}
	out = append(out, kept[insert:]...)
	return out, true
}

func isProblemStructuralLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	return strings.HasPrefix(trimmed, `\begin{problem}`) ||
		strings.HasPrefix(trimmed, `\end{problem}`) ||
		isProblemCommandLine(trimmed)
}

func figureBlockEnd(lines []string, start int) (int, bool) {
	trimmed := strings.TrimSpace(lines[start])
	if startsWithMovableFigureCommand(trimmed) {
		return start + 1, true
	}
	if trimmed != `\begin{center}` {
		return 0, false
	}
	hasFigure := false
	for i := start + 1; i < len(lines); i++ {
		inner := strings.TrimSpace(lines[i])
		if startsWithMovableFigureCommand(inner) {
			hasFigure = true
		}
		if inner == `\end{center}` {
			if hasFigure {
				return i + 1, true
			}
			return 0, false
		}
	}
	return 0, false
}

func startsWithMovableFigureCommand(line string) bool {
	for _, prefix := range []string{
		`\bitmapfigure`,
		`\bitmapinclude`,
		`\includegraphics`,
		`\originalincludegraphics`,
		`\makebox`,
	} {
		if strings.HasPrefix(line, prefix) && (strings.Contains(line, `includegraphics`) || strings.Contains(line, `bitmap`)) {
			return true
		}
	}
	return false
}

func isBlankLine(line string) bool {
	return strings.TrimSpace(line) == ""
}

func classifyChange(before, after string) string {
	if containsExamDisplayCommand(before) || (strings.Contains(before, `\(`) && strings.Count(after, `\(`) < strings.Count(before, `\(`)) {
		return "custom_display_math_cleanup"
	}
	if before != rewriteBareNegativeNumbersLine(before) && strings.Contains(after, `\(-`) {
		return "bare_negative_number"
	}
	if strings.Contains(before, ",") && strings.Contains(after, "，") {
		return "text_fullwidth_comma"
	}
	if (strings.Contains(before, ":") && strings.Contains(after, "：")) ||
		(strings.Contains(before, ";") && strings.Contains(after, "；")) {
		return "text_fullwidth_punct"
	}
	if strings.Contains(after, `\begin{enumerate}`) || strings.Contains(after, `\begin{circlelist}`) {
		return "inline_list_structure"
	}
	if rewriteQuadrantFillSegment(before) != before {
		return "quadrant_fill_position"
	}
	if before != rewriteShanghaiChapter(before) {
		return "shanghai_pre2000_title"
	}
	if before != rewriteOldTrigSymbols(before) {
		return "old_trig_symbol"
	}
	if strings.Contains(after, `\(`) && strings.Count(after, `\(`) > strings.Count(before, `\(`) {
		return "naked_latin_math"
	}
	return "subproblem_label"
}

func rewriteBareNegativeNumbersLine(line string) string {
	oldNegative := enableNegativeNumbers
	oldPunctuation := enablePunctuation
	oldQuadrant := enableQuadrantFill
	oldLabels := enableLabels
	oldLatin := enableLatin
	defer func() {
		enableNegativeNumbers = oldNegative
		enablePunctuation = oldPunctuation
		enableQuadrantFill = oldQuadrant
		enableLabels = oldLabels
		enableLatin = oldLatin
	}()
	enableNegativeNumbers = true
	enablePunctuation = false
	enableQuadrantFill = false
	mode := mathNone
	return rewriteLineOutsideMath(line, &mode, false, false)
}

func backupOriginal(path string, data []byte, backupRoot string) error {
	target := filepath.Join(backupRoot, path)
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return err
	}
	return os.WriteFile(target, data, 0644)
}

func trimLine(s string) string {
	s = strings.TrimSpace(s)
	if len([]rune(s)) <= 220 {
		return s
	}
	runes := []rune(s)
	return string(runes[:220]) + "..."
}

func exitRewriteErr(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
