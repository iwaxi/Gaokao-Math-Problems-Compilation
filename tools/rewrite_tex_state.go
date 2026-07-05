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
var enableUnitSpacing bool
var onlyOptionalLabels bool
var onlyChineseFullStops bool

func main() {
	root := flag.String("root", "content", "content root or a single TeX file")
	write := flag.Bool("write", false, "write changes to files")
	optionalOnly := flag.Bool("optional-labels-only", false, "rewrite optional A/B/C/D labels or optionlist blocks into separate problems")
	titles := flag.Bool("titles", true, "rewrite title-level normalizations")
	labels := flag.Bool("labels", true, "rewrite subproblem labels")
	latin := flag.Bool("latin", false, "rewrite naked Latin math tokens outside math mode")
	trig := flag.Bool("trig", true, "rewrite old trig symbols tg/ctg/arctg to tan/cot/arctan")
	punctuation := flag.Bool("punct", true, "rewrite Chinese prose punctuation outside math mode")
	quadrantFill := flag.Bool("quadrant-fill", true, "rewrite quadrant fill blanks into 第\\fillinblank{}象限")
	negativeNumbers := flag.Bool("negative-numbers", true, "rewrite bare negative numbers outside math mode")
	fillBlanks := flag.Bool("fill-blanks", true, "rewrite underline blanks to \\fillinblank{}")
	unitSpacing := flag.Bool("unit-spacing", true, "rewrite number-unit spacing inside TeX unit commands")
	chineseFullStopsOnly := flag.Bool("chinese-full-stops-only", false, "only rewrite Chinese full stops outside math mode")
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
	enableUnitSpacing = *unitSpacing
	onlyOptionalLabels = *optionalOnly
	onlyChineseFullStops = *chineseFullStopsOnly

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
			backupRoot = filepath.Join("tmp", "content_backup", time.Now().Format("20060102_150405")+"_tex_rewrite_state")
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
	if onlyOptionalLabels {
		var changes []rewriteChange
		rewritten := recordRewriteStage(path, input, rewriteOptionalLabelBlocks, "optional_label_block", "optional A/B/C/D labels", "separate problems", &changes)
		return rewritten, changes
	}
	if onlyChineseFullStops {
		var changes []rewriteChange
		rewritten := recordRewriteStage(path, input, rewriteChineseFullStops, "chinese_full_stop", "Chinese full stop", "ASCII period", &changes)
		return rewritten, changes
	}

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
		if enableUnitSpacing {
			rewritten = rewriteNumberUnitSpacing(rewritten)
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
			oldNegativeNumbers := enableNegativeNumbers
			if isLikelyTikzCommandLine(rewritten) {
				enablePunctuation = false
				enableNegativeNumbers = false
			}
			rewritten = rewriteLineOutsideMath(rewritten, &mode, labelAllowed, latinAllowed)
			enablePunctuation = oldPunctuation
			enableNegativeNumbers = oldNegativeNumbers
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
	rewrittenOutput = recordRewriteStage(path, rewrittenOutput, rewriteProblemDisplayMath, "problem_display_math", "display math in problem stem", "inline math in problem stem", &changes)
	rewrittenOutput = recordRewriteStage(path, rewrittenOutput, rewriteCircleListTrailingQuestions, "circlelist_trailing_question", "trailing question inside circlelist item", "trailing question after circlelist", &changes)
	rewrittenOutput = recordRewriteStage(path, rewrittenOutput, rewriteStandaloneSubquestionBlocks, "standalone_subquestion_block", "standalone （1）/（2） subquestion lines", "enumerate subquestion block", &changes)
	rewrittenOutput = recordRewriteStage(path, rewrittenOutput, rewriteRawChoiceBlocks, "raw_choice_block", "raw A/B/C/D option lines", `\choices option block`, &changes)
	rewrittenOutput = recordRewriteStage(path, rewrittenOutput, rewriteConditionEnumerateBlocks, "condition_enumerate_block", "condition list in enumerate", "condition list in circlelist", &changes)
	rewrittenOutput = recordRewriteStage(path, rewrittenOutput, rewriteRomanEnumerateBlocks, "roman_enumerate_block", "roman subquestion enumerate", "romanlist subquestion block", &changes)
	rewrittenOutput = recordRewriteStage(path, rewrittenOutput, rewriteRomanListBlocks, "romanlist_environment", "romanlist subquestion block", "enumerate subquestion block", &changes)
	rewrittenOutput = recordRewriteStage(path, rewrittenOutput, rewriteManualEnumerateItemLabels, "manual_enumerate_item_label", "manual enumerate item labels", "plain enumerate items", &changes)
	rewrittenOutput = recordRewriteStage(path, rewrittenOutput, rewriteSolutionSubquestionParagraphs, "solution_subquestion_paragraph", "adjacent solution subquestions", "blank-line separated solution subquestions", &changes)
	rewrittenOutput = recordRewriteStage(path, rewrittenOutput, rewriteProblemFillBlankParentheses, "fillblank_parentheses", "fill blank written as （\\quad）", `\fillinblank{}`, &changes)
	rewrittenOutput = recordRewriteStage(path, rewrittenOutput, rewriteMissingFillBlanksInFillblankSection, "missing_fillblank", "fillblank section problem without blank", `\fillinblank{}`, &changes)
	rewrittenOutput = recordRewriteStage(path, rewrittenOutput, rewriteProblemFigurePlacement, "problem_figure_placement", "condition figure before subquestions", "condition figure after subquestions", &changes)
	rewrittenOutput = recordRewriteStage(path, rewrittenOutput, rewriteSolutionFigurePlacement, "solution_figure_placement", "solution figure outside solution", "solution figure inside solution", &changes)
	rewrittenOutput = recordRewriteStage(path, rewrittenOutput, rewriteTinyConditionFigures, "tiny_condition_figure", "tiny condition figure", "larger condition figure", &changes)
	rewrittenOutput = recordRewriteStage(path, rewrittenOutput, rewriteOptionalLabelBlocks, "optional_label_block", "optional A/B/C/D labels", "separate problems", &changes)
	rewrittenOutput = recordRewriteStage(path, rewrittenOutput, rewriteExamOrganizationLines, "exam_organization_line", "exam organization line", "removed exam organization line", &changes)
	rewrittenOutput = recordRewriteStage(path, rewrittenOutput, rewriteEnvironmentSpacing, "environment_spacing", "adjacent environments", "blank line between environments", &changes)
	return rewrittenOutput, changes
}

func recordRewriteStage(path string, input string, fn func(string) string, kind string, before string, after string, changes *[]rewriteChange) string {
	output := fn(input)
	if output != input {
		*changes = append(*changes, rewriteChange{
			kind:   kind,
			path:   path,
			line:   1,
			before: before,
			after:  after,
		})
	}
	return output
}

func rewriteProblemDisplayMath(input string) string {
	lines := strings.SplitAfter(input, "\n")
	var out []string
	changed := false
	inProblem := false
	for i := 0; i < len(lines); {
		line, suffix := splitRewriteLineEnding(lines[i])
		trimmed := strings.TrimSpace(line)
		if startsRewriteProblem(trimmed) {
			inProblem = true
		}
		if inProblem {
			if mathLines, next, ok := collectDisplayMathBlock(lines, i); ok {
				inline := `\(` + flattenDisplayMathLines(mathLines) + `\)`
				if len(out) > 0 && !isBlankLine(out[len(out)-1]) && !strings.HasPrefix(strings.TrimSpace(out[len(out)-1]), `\begin`) {
					prevLine, prevSuffix := splitRewriteLineEnding(out[len(out)-1])
					out[len(out)-1] = strings.TrimRightFunc(prevLine, unicode.IsSpace) + " " + inline + prevSuffix
				} else {
					out = append(out, inline+"\n")
				}
				changed = true
				i = next
				continue
			}
		}
		out = append(out, line+suffix)
		if endsRewriteProblem(trimmed) {
			inProblem = false
		}
		i++
	}
	if !changed {
		return input
	}
	return strings.Join(out, "")
}

func collectDisplayMathBlock(lines []string, start int) ([]string, int, bool) {
	line, _ := splitRewriteLineEnding(lines[start])
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, `\[`) {
		var mathLines []string
		first := strings.TrimSpace(strings.TrimPrefix(trimmed, `\[`))
		if end := strings.Index(first, `\]`); end >= 0 {
			mathLines = append(mathLines, first[:end])
			return mathLines, start + 1, true
		}
		if first != "" {
			mathLines = append(mathLines, first)
		}
		for i := start + 1; i < len(lines); i++ {
			current, _ := splitRewriteLineEnding(lines[i])
			part := strings.TrimSpace(current)
			if end := strings.Index(part, `\]`); end >= 0 {
				if strings.TrimSpace(part[:end]) != "" {
					mathLines = append(mathLines, part[:end])
				}
				return mathLines, i + 1, true
			}
			mathLines = append(mathLines, part)
		}
		return nil, start, false
	}
	for _, env := range []string{"align", "align*", "equation", "equation*", "gather", "gather*", "aligned"} {
		begin := `\begin{` + env + `}`
		if !strings.HasPrefix(trimmed, begin) {
			continue
		}
		endEnv := `\end{` + env + `}`
		var mathLines []string
		first := strings.TrimSpace(strings.TrimPrefix(trimmed, begin))
		if end := strings.Index(first, endEnv); end >= 0 {
			mathLines = append(mathLines, first[:end])
			return mathLines, start + 1, true
		}
		if first != "" {
			mathLines = append(mathLines, first)
		}
		for i := start + 1; i < len(lines); i++ {
			current, _ := splitRewriteLineEnding(lines[i])
			part := strings.TrimSpace(current)
			if end := strings.Index(part, endEnv); end >= 0 {
				if strings.TrimSpace(part[:end]) != "" {
					mathLines = append(mathLines, part[:end])
				}
				return mathLines, i + 1, true
			}
			mathLines = append(mathLines, part)
		}
		return nil, start, false
	}
	return nil, start, false
}

func flattenDisplayMathLines(lines []string) string {
	var parts []string
	for _, line := range lines {
		part := strings.TrimSpace(line)
		if part == "" {
			continue
		}
		part = strings.TrimSuffix(part, `\\`)
		part = strings.ReplaceAll(part, "&", "")
		part = strings.TrimSpace(part)
		if part != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, " ")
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
		if r == utf8.RuneError && size == 1 {
			out.WriteByte(line[i])
			i++
			continue
		}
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
	if strings.Contains(line, `\begin{array}`) || strings.Contains(line, `\begin{tabular}`) {
		return line
	}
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

func rewriteNumberUnitSpacing(line string) string {
	var out strings.Builder
	for i := 0; i < len(line); {
		if !isASCIIDigit(line[i]) {
			out.WriteByte(line[i])
			i++
			continue
		}
		end, ok := readRewriteDecimalNumberEnd(line[i:])
		if !ok {
			out.WriteByte(line[i])
			i++
			continue
		}
		number := line[i : i+end]
		rest := line[i+end:]
		if rewritten, size, ok := rewriteImmediateUnitCommand(rest); ok {
			out.WriteString(number)
			out.WriteString(rewritten)
			i += end + size
			continue
		}
		out.WriteString(number)
		i += end
	}
	return out.String()
}

func readRewriteDecimalNumberEnd(s string) (int, bool) {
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

func rewriteImmediateUnitCommand(rest string) (string, int, bool) {
	switch {
	case strings.HasPrefix(rest, `\text{`):
		arg, size, ok := readRewriteSimpleBraceArgWithSize(rest[len(`\text`):])
		if !ok || arg == "" || !startsWithRewriteKnownUnit(arg) {
			return "", 0, false
		}
		first, _ := utf8.DecodeRuneInString(arg)
		if unicode.IsSpace(first) || first == '~' || first == '\\' {
			return "", 0, false
		}
		return `\text{ ` + arg + `}`, len(`\text`) + size, true
	case strings.HasPrefix(rest, `\mathrm{`):
		arg, size, ok := readRewriteSimpleBraceArgWithSize(rest[len(`\mathrm`):])
		if !ok || arg == "" || !startsWithRewriteKnownUnit(arg) {
			return "", 0, false
		}
		first, _ := utf8.DecodeRuneInString(arg)
		if unicode.IsSpace(first) || first == '~' || first == '\\' {
			return "", 0, false
		}
		return ` \mathrm{~` + arg + `}`, len(`\mathrm`) + size, true
	default:
		return "", 0, false
	}
}

func readRewriteSimpleBraceArgWithSize(s string) (string, int, bool) {
	if s == "" || s[0] != '{' {
		return "", 0, false
	}
	for i := 1; i < len(s); i++ {
		if s[i] == '}' {
			return s[1:i], i + 1, true
		}
		if s[i] == '{' {
			return "", 0, false
		}
	}
	return "", 0, false
}

func startsWithRewriteKnownUnit(arg string) bool {
	for _, unit := range rewriteKnownUnitPrefixes {
		if strings.HasPrefix(arg, unit) {
			return true
		}
	}
	return false
}

var rewriteKnownUnitPrefixes = []string{
	"cm", "mm", "km", "kg", "g", "m", "L", "l", "s", "min", "h",
	"厘米", "毫米", "千米", "米", "千克", "克", "秒", "分", "小时", "寸",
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
			segment := line[i : i+next]
			if *mode == mathInlineParen {
				segment = rewriteInlineLimitDisplaystyle(segment)
			}
			out.WriteString(segment)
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

func rewriteChineseFullStops(input string) string {
	lines := strings.SplitAfter(input, "\n")
	var out strings.Builder
	for _, lineWithNL := range lines {
		line, suffix := splitRewriteLineEnding(lineWithNL)
		out.WriteString(rewriteChineseFullStopsTextSegment(line))
		out.WriteString(suffix)
	}
	return out.String()
}

func rewriteChineseFullStopsLine(line string, mode *mathMode) string {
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
			out.WriteString(rewriteChineseFullStopsTextSegment(line[i : i+nextMath]))
			i += nextMath
			continue
		}
		out.WriteString(rewriteChineseFullStopsTextSegment(line[i:]))
		return out.String()
	}
	return out.String()
}

func rewriteChineseFullStopsTextSegment(segment string) string {
	head, tail := splitAtComment(segment)
	return strings.ReplaceAll(head, "。", ".") + tail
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
		if enablePunctuation && strings.HasPrefix(segment[i:], "。") {
			out.WriteByte('.')
			i += len("。")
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
		if r == utf8.RuneError && size == 1 {
			out.WriteByte(segment[i])
			i++
			continue
		}
		out.WriteRune(r)
		i += size
	}
	return out.String()
}

func rewriteInlineLimitDisplaystyle(segment string) string {
	if !strings.HasSuffix(segment, `\)`) || !strings.Contains(segment, `\lim_`) {
		return segment
	}
	body := strings.TrimSuffix(segment, `\)`)
	var out strings.Builder
	for start := 0; start < len(body); {
		pos := strings.Index(body[start:], `\lim_`)
		if pos < 0 {
			out.WriteString(body[start:])
			break
		}
		pos += start
		out.WriteString(body[start:pos])
		before := strings.TrimRightFunc(body[:pos], unicode.IsSpace)
		if !strings.HasSuffix(before, `\displaystyle`) {
			out.WriteString(`\displaystyle`)
		}
		out.WriteString(`\lim_`)
		start = pos + len(`\lim_`)
	}
	out.WriteString(`\)`)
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
			if items, next, ok := collectStandaloneCircledSubquestionBlock(lines, i); ok {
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

func collectStandaloneCircledSubquestionBlock(lines []string, start int) ([]string, int, bool) {
	var items []string
	expected := 1
	i := start
	for i < len(lines) {
		line, _ := splitRewriteLineEnding(lines[i])
		trimmed := strings.TrimSpace(line)
		num, item, ok := parseStandaloneCircledSubquestionLine(trimmed)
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

func parseStandaloneCircledSubquestionLine(trimmed string) (int, string, bool) {
	num, size, ok := readCircledListMarker(trimmed)
	if !ok || num < 1 || num > 9 {
		return 0, "", false
	}
	item := strings.TrimSpace(trimmed[size:])
	if item == "" {
		return 0, "", false
	}
	return num, item, true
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
		{" 这三个条件中任选一个", len(" ")},
		{"这三个条件中任选一个", 0},
		{" 这两个条件中任选一个", len(" ")},
		{"这两个条件中任选一个", 0},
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
		"这三个条件中任选一个", "这两个条件中任选一个",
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
	markers = append(markers, collectInlineMathCircledMarkers(line)...)
	sort.Slice(markers, func(i, j int) bool {
		return markers[i].start < markers[j].start
	})
	return markers
}

func collectInlineMathCircledMarkers(line string) []inlineListMarker {
	var markers []inlineListMarker
	for i := 0; i < len(line); {
		if strings.HasPrefix(line[i:], `\(\circled{`) {
			start := i + len(`\(\circled{`)
			j := start
			for j < len(line) && isASCIIDigit(line[j]) {
				j++
			}
			if j > start && strings.HasPrefix(line[j:], `}\)`) {
				num, err := strconv.Atoi(line[start:j])
				if err == nil {
					markers = append(markers, inlineListMarker{
						start: i,
						end:   j + len(`}\)`),
						num:   num,
					})
					i = j + len(`}\)`)
					continue
				}
			}
		}
		_, size := utf8.DecodeRuneInString(line[i:])
		i += size
	}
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
	return strings.HasSuffix(prefix, "：") || strings.HasSuffix(prefix, ":") || strings.Contains(prefix, "条件")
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

func rewriteRawChoiceBlocks(input string) string {
	lines := strings.SplitAfter(input, "\n")
	var out []string
	changed := false
	inProblem := false
	for i := 0; i < len(lines); {
		line, suffix := splitRewriteLineEnding(lines[i])
		trimmed := strings.TrimSpace(line)
		if startsRewriteProblem(trimmed) {
			inProblem = true
		}
		if inProblem {
			if trimmed != "" {
				if options, next, ok := collectRawChoiceBlock(lines, i); ok {
					out = append(out, `\choices`+"\n")
					for _, option := range options {
						out = append(out, "    {"+cleanChoiceContent(option)+"}\n")
					}
					changed = true
					i = next
					continue
				}
			}
			if strings.HasPrefix(trimmed, `\choices`) {
				out = append(out, line+suffix)
				i++
				for arg := 0; arg < 4 && i < len(lines); arg++ {
					argLine, argSuffix := splitRewriteLineEnding(lines[i])
					rewritten := rewriteChoiceArgumentLine(argLine)
					if rewritten != argLine {
						changed = true
					}
					out = append(out, rewritten+argSuffix)
					i++
				}
				continue
			}
		}
		out = append(out, line+suffix)
		if endsRewriteProblem(trimmed) {
			inProblem = false
		}
		i++
	}
	if !changed {
		return input
	}
	return strings.Join(out, "")
}

func collectRawChoiceBlock(lines []string, start int) ([]string, int, bool) {
	expected := []string{"A", "B", "C", "D"}
	var options []string
	i := start
	for _, label := range expected {
		for i < len(lines) && isBlankLine(lines[i]) {
			i++
		}
		if i >= len(lines) {
			return nil, start, false
		}
		line, _ := splitRewriteLineEnding(lines[i])
		got, body, ok := parseRawChoiceLine(strings.TrimSpace(line))
		if !ok || got != label {
			return nil, start, false
		}
		options = append(options, body)
		i++
	}
	return options, i, true
}

func parseRawChoiceLine(trimmed string) (string, string, bool) {
	if len(trimmed) < 3 {
		return "", "", false
	}
	label := trimmed[:1]
	if label < "A" || label > "D" {
		return "", "", false
	}
	rest := strings.TrimLeftFunc(trimmed[1:], unicode.IsSpace)
	for _, sep := range []string{".", "．", "、"} {
		if strings.HasPrefix(rest, sep) {
			body := strings.TrimSpace(strings.TrimPrefix(rest, sep))
			return label, body, body != ""
		}
	}
	return "", "", false
}

func rewriteChoiceArgumentLine(line string) string {
	indentLen := len(line) - len(strings.TrimLeft(line, " \t"))
	indent := line[:indentLen]
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "{") || !strings.HasSuffix(trimmed, "}") {
		return line
	}
	body := strings.TrimSpace(trimmed[1 : len(trimmed)-1])
	cleaned := cleanChoiceContent(body)
	if cleaned == body {
		return line
	}
	return indent + "{" + cleaned + "}"
}

func cleanChoiceContent(content string) string {
	content = strings.TrimSpace(content)
	if inner, ok := singleCommandBraceArgument(content, `\parbox`); ok {
		content = inner
	}
	if inner, ok := singleCommandBraceArgument(content, `\shortstack`); ok {
		content = inner
	}
	content = strings.ReplaceAll(content, `\centering`, "")
	content = strings.ReplaceAll(content, `\\`, " ")
	content = regexp.MustCompile(`[ \t　]+`).ReplaceAllString(content, " ")
	content = regexp.MustCompile(`([，、；：]) `).ReplaceAllString(content, `$1`)
	content = regexp.MustCompile(`([\p{Han}]) ([\p{Han}])`).ReplaceAllString(content, `$1$2`)
	return strings.TrimSpace(content)
}

func singleCommandBraceArgument(content string, command string) (string, bool) {
	if !strings.HasPrefix(content, command) {
		return "", false
	}
	i := len(command)
	for i < len(content) && content[i] == '[' {
		next := strings.Index(content[i:], "]")
		if next < 0 {
			return "", false
		}
		i += next + 1
	}
	for i < len(content) && content[i] == '{' {
		end, ok := matchingBraceEnd(content, i)
		if !ok {
			return "", false
		}
		arg := content[i+1 : end]
		i = end + 1
		if strings.TrimSpace(content[i:]) == "" {
			return arg, true
		}
	}
	return "", false
}

func matchingBraceEnd(s string, open int) (int, bool) {
	if open >= len(s) || s[open] != '{' {
		return 0, false
	}
	depth := 0
	for i := open; i < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		switch s[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i, true
			}
		}
	}
	return 0, false
}

func rewriteConditionEnumerateBlocks(input string) string {
	lines := strings.SplitAfter(input, "\n")
	var out []string
	changed := false
	inProblem := false
	for i := 0; i < len(lines); {
		line, suffix := splitRewriteLineEnding(lines[i])
		trimmed := strings.TrimSpace(line)
		if startsRewriteProblem(trimmed) {
			inProblem = true
		}
		if inProblem && strings.HasPrefix(trimmed, `\begin{enumerate}`) {
			if end := matchingEnumerateBlockEnd(lines, i); end >= 0 {
				intro := previousNonBlankLine(out)
				if block, ok := rewriteConditionEnumerateBlock(intro, lines[i:end+1]); ok {
					out = append(out, block...)
					changed = true
					i = end + 1
					continue
				}
			}
		}
		out = append(out, line+suffix)
		if endsRewriteProblem(trimmed) {
			inProblem = false
		}
		i++
	}
	if !changed {
		return input
	}
	return strings.Join(out, "")
}

func matchingEnumerateBlockEnd(lines []string, start int) int {
	depth := 0
	for i := start; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, `\begin{enumerate}`) {
			depth++
		}
		if strings.HasPrefix(trimmed, `\end{enumerate}`) {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func previousNonBlankLine(lines []string) string {
	for i := len(lines) - 1; i >= 0; i-- {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func rewriteConditionEnumerateBlock(intro string, block []string) ([]string, bool) {
	inner := block[1 : len(block)-1]
	items := parseTopLevelEnumerateItems(inner)
	if len(items) == 0 {
		return nil, false
	}
	flat := make([]string, 0, len(items))
	for _, item := range items {
		flat = append(flat, flattenEnumerateItem(item.lines))
	}
	blockText := strings.Join(flat, "\n")
	if strings.Contains(blockText, "这三个条件中任选一个") || strings.Contains(blockText, "这两个条件中任选一个") {
		return buildConditionOnlyEnumerate(flat), true
	}
	if isPropertyListIntro(intro) && len(flat) >= 2 {
		return buildPropertyConditionEnumerate(items, flat), true
	}
	return nil, false
}

type rewriteEnumItem struct {
	lines []string
}

func parseTopLevelEnumerateItems(lines []string) []rewriteEnumItem {
	var items []rewriteEnumItem
	var current []string
	depth := 1
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if depth == 1 && strings.HasPrefix(trimmed, `\item`) {
			if len(current) > 0 {
				items = append(items, rewriteEnumItem{lines: current})
			}
			current = []string{line}
			continue
		}
		if strings.HasPrefix(trimmed, `\begin{enumerate}`) {
			depth++
		}
		if strings.HasPrefix(trimmed, `\end{enumerate}`) {
			depth--
		}
		if len(current) > 0 {
			current = append(current, line)
		}
	}
	if len(current) > 0 {
		items = append(items, rewriteEnumItem{lines: current})
	}
	return items
}

func flattenEnumerateItem(lines []string) string {
	var parts []string
	for _, lineWithNL := range lines {
		line, _ := splitRewriteLineEnding(lineWithNL)
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, `\begin{enumerate}`) || strings.HasPrefix(trimmed, `\end{enumerate}`) {
			continue
		}
		if strings.HasPrefix(trimmed, `\item`) {
			trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, `\item`))
		}
		if trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	return strings.Join(parts, " ")
}

func buildConditionOnlyEnumerate(items []string) []string {
	var out []string
	out = append(out, `\begin{circlelist}`+"\n")
	suffix := ""
	for i, item := range items {
		body := item
		if i == len(items)-1 {
			body, suffix = splitConditionSuffix(body)
		}
		body = strings.TrimRight(strings.TrimSpace(body), "，,；;")
		out = append(out, `\item `+strings.TrimSpace(body)+"\n")
	}
	out = append(out, `\end{circlelist}`+"\n")
	if suffix != "" {
		out = append(out, "\n", suffix+"\n")
	}
	return out
}

func buildPropertyConditionEnumerate(items []rewriteEnumItem, flat []string) []string {
	var out []string
	out = append(out, `\begin{circlelist}`+"\n")
	out = append(out, `\item `+strings.TrimSpace(flat[0])+"\n")
	second, nested := splitNestedEnumerateLines(items[1].lines)
	out = append(out, `\item `+strings.TrimSpace(flattenEnumerateItem(second))+"\n")
	out = append(out, `\end{circlelist}`+"\n")

	var subitems []string
	if len(nested) > 0 {
		subitems = flattenNestedEnumerateItems(nested)
	}
	for _, item := range flat[2:] {
		subitems = append(subitems, item)
	}
	if len(subitems) > 0 {
		out = append(out, "\n", `\begin{enumerate}`+"\n")
		for _, item := range subitems {
			out = append(out, `\item `+strings.TrimSpace(item)+"\n")
		}
		out = append(out, `\end{enumerate}`+"\n")
	}
	return out
}

func rewriteRomanEnumerateBlocks(input string) string {
	lines := strings.SplitAfter(input, "\n")
	var out []string
	changed := false
	inProblem := false
	var enumStack []bool
	for _, raw := range lines {
		line, suffix := splitRewriteLineEnding(raw)
		trimmed := strings.TrimSpace(line)
		if startsRewriteProblem(trimmed) {
			inProblem = true
			enumStack = nil
		}
		if inProblem {
			if len(enumStack) == 0 && isRomanEnumerateBegin(trimmed) {
				out = append(out, leadingWhitespace(line)+`\begin{enumerate}`+suffix)
				enumStack = append(enumStack, true)
				changed = true
				continue
			}
			if strings.HasPrefix(trimmed, `\begin{enumerate}`) {
				enumStack = append(enumStack, false)
			} else if strings.HasPrefix(trimmed, `\end{enumerate}`) && len(enumStack) > 0 {
				roman := enumStack[len(enumStack)-1]
				enumStack = enumStack[:len(enumStack)-1]
				if roman {
					out = append(out, leadingWhitespace(line)+`\end{enumerate}`+suffix)
					changed = true
					continue
				}
			}
		}
		out = append(out, line+suffix)
		if endsRewriteProblem(trimmed) {
			inProblem = false
			enumStack = nil
		}
	}
	if !changed {
		return input
	}
	return strings.Join(out, "")
}

func isRomanEnumerateBegin(trimmed string) bool {
	if !strings.HasPrefix(trimmed, `\begin{enumerate}[`) || !strings.Contains(trimmed, `\roman*`) {
		return false
	}
	return strings.Contains(trimmed, `（`) || strings.Contains(trimmed, `(`)
}

func rewriteRomanListBlocks(input string) string {
	replacer := strings.NewReplacer(
		`\begin{romanlist}`, `\begin{enumerate}`,
		`\end{romanlist}`, `\end{enumerate}`,
	)
	return replacer.Replace(input)
}

func rewriteManualEnumerateItemLabels(input string) string {
	replacer := strings.NewReplacer(
		`\item[(1)]`, `\item`,
		`\item[(2)]`, `\item`,
		`\item[(3)]`, `\item`,
		`\item[(4)]`, `\item`,
		`\item[(5)]`, `\item`,
		`\item[(i)]`, `\item`,
		`\item[(ii)]`, `\item`,
		`\item[(iii)]`, `\item`,
	)
	return replacer.Replace(input)
}

func rewriteSolutionSubquestionParagraphs(input string) string {
	lines := strings.SplitAfter(input, "\n")
	var out []string
	changed := false
	inSolution := false
	prevBlank := true
	for _, lineWithNL := range lines {
		line, suffix := splitRewriteLineEnding(lineWithNL)
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, `\begin{solution}`) || strings.HasPrefix(trimmed, `\solution{`) {
			inSolution = true
			prevBlank = true
			out = append(out, line+suffix)
			continue
		}
		if !inSolution {
			out = append(out, line+suffix)
			continue
		}
		if strings.HasPrefix(trimmed, `\end{solution}`) {
			out = append(out, line+suffix)
			inSolution = false
			prevBlank = true
			continue
		}
		pieces := splitSolutionSubquestionLine(line)
		for idx, piece := range pieces {
			if idx > 0 {
				if len(out) > 0 && !isBlankLine(out[len(out)-1]) {
					out = append(out, "\n")
					changed = true
				}
			} else if !prevBlank && startsRewriteSolutionSubquestionParagraph(piece) {
				out = append(out, "\n")
				changed = true
			}
			pieceSuffix := suffix
			if idx < len(pieces)-1 {
				pieceSuffix = "\n"
			}
			out = append(out, piece+pieceSuffix)
			prevBlank = strings.TrimSpace(piece) == ""
		}
	}
	if !changed {
		return input
	}
	return strings.Join(out, "")
}

func splitSolutionSubquestionLine(line string) []string {
	var starts []int
	scanOutsideMathRanges(line, func(start int, end int) {
		for i := start; i < end; {
			num, size, ok := readOrderedListMarker(line[i:end])
			if ok {
				before := line[:i]
				after := strings.TrimSpace(line[i+size:])
				if num > 1 && strings.TrimSpace(before) != "" && after != "" && isSolutionSubquestionSplitBoundary(beforeNonSpace(before)) {
					starts = append(starts, i)
				}
				i += size
				continue
			}
			_, runeSize := utf8.DecodeRuneInString(line[i:end])
			i += runeSize
		}
	})
	if len(starts) == 0 {
		return []string{line}
	}
	pieces := make([]string, 0, len(starts)+1)
	last := 0
	for _, start := range starts {
		pieces = append(pieces, strings.TrimRightFunc(line[last:start], unicode.IsSpace))
		last = start
	}
	pieces = append(pieces, strings.TrimLeftFunc(line[last:], unicode.IsSpace))
	return pieces
}

func startsRewriteSolutionSubquestionParagraph(line string) bool {
	trimmed := strings.TrimSpace(line)
	trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, `\qquad`))
	trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, `\quad`))
	num, size, ok := readOrderedListMarker(trimmed)
	return ok && num > 1 && strings.TrimSpace(trimmed[size:]) != ""
}

func isSolutionSubquestionSplitBoundary(r rune) bool {
	switch r {
	case '.', '。', ';', '；', '!', '！', '?', '？':
		return true
	default:
		return false
	}
}

func leadingWhitespace(line string) string {
	return line[:len(line)-len(strings.TrimLeftFunc(line, unicode.IsSpace))]
}

func splitNestedEnumerateLines(lines []string) ([]string, []string) {
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), `\begin{enumerate}`) {
			return lines[:i], lines[i:]
		}
	}
	return lines, nil
}

func flattenNestedEnumerateItems(lines []string) []string {
	if len(lines) < 2 {
		return nil
	}
	items := parseTopLevelEnumerateItems(lines[1 : len(lines)-1])
	var flat []string
	for _, item := range items {
		flat = append(flat, flattenEnumerateItem(item.lines))
	}
	return flat
}

func splitConditionSuffix(item string) (string, string) {
	for _, needle := range []string{"这三个条件中任选一个", "这两个条件中任选一个", "这些条件中任选一个"} {
		if pos := strings.Index(item, needle); pos >= 0 {
			body := strings.TrimRight(strings.TrimSpace(item[:pos]), "，,；;")
			return body, strings.TrimSpace(item[pos:])
		}
	}
	return item, ""
}

func isPropertyListIntro(intro string) bool {
	for _, cue := range []string{"给出两个性质", "给出下列性质", "给出以下性质", "有下列性质", "有以下性质"} {
		if strings.Contains(intro, cue) {
			return true
		}
	}
	return false
}

func rewriteProblemFillBlankParentheses(input string) string {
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
			block := append([]string(nil), lines[i:end]...)
			if !blockContainsChoices(block) {
				for j, lineWithNL := range block {
					line, suffix := splitRewriteLineEnding(lineWithNL)
					rewritten := rewriteFillBlankParenthesesLine(line)
					if rewritten != line {
						changed = true
					}
					block[j] = rewritten + suffix
				}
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

func blockContainsChoices(block []string) bool {
	for _, line := range block {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, `\choices`) || strings.HasPrefix(trimmed, `\choiceentry`) {
			return true
		}
	}
	return false
}

func rewriteMissingFillBlanksInFillblankSection(input string) string {
	lines := strings.SplitAfter(input, "\n")
	changed := false
	currentSection := ""
	for i := 0; i < len(lines); i++ {
		line, _ := splitRewriteLineEnding(lines[i])
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, `\section`) {
			currentSection = ""
			if name, ok := rewriteSectionName(trimmed); ok {
				currentSection = name
			}
			continue
		}
		if currentSection != "填空题" || !strings.HasPrefix(trimmed, `\begin{problem}`) {
			continue
		}
		end := i + 1
		for end < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[end]), `\end{problem}`) {
			end++
		}
		if end >= len(lines) || problemBlockHasFillBlank(lines[i:end+1]) || problemBlockHasChoices(lines[i:end+1]) {
			i = end
			continue
		}
		target := lastFillblankCandidateLine(lines, i+1, end)
		if target < 0 {
			i = end
			continue
		}
		targetLine, suffix := splitRewriteLineEnding(lines[target])
		lines[target] = appendFillBlankToLine(targetLine) + suffix
		changed = true
		i = end
	}
	if !changed {
		return input
	}
	return strings.Join(lines, "")
}

func rewriteSectionName(trimmed string) (string, bool) {
	start := strings.Index(trimmed, "{")
	if start < 0 {
		return "", false
	}
	end := strings.Index(trimmed[start+1:], "}")
	if end < 0 {
		return "", false
	}
	return trimmed[start+1 : start+1+end], true
}

func problemBlockHasFillBlank(lines []string) bool {
	for _, line := range lines {
		if strings.Contains(line, `\fillinblank{}`) {
			return true
		}
	}
	return false
}

func problemBlockHasChoices(lines []string) bool {
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, `\choices`) || strings.HasPrefix(trimmed, `\choiceentry`) {
			return true
		}
	}
	return false
}

func lastFillblankCandidateLine(lines []string, start int, end int) int {
	for i := end - 1; i >= start; i-- {
		line, _ := splitRewriteLineEnding(lines[i])
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || isProblemStructuralLine(line) || startsWithMovableFigureCommand(trimmed) {
			continue
		}
		if strings.HasPrefix(trimmed, `\begin{center}`) || strings.HasPrefix(trimmed, `\end{center}`) ||
			strings.HasPrefix(trimmed, `\vspace`) {
			continue
		}
		return i
	}
	return -1
}

func appendFillBlankToLine(line string) string {
	head, comment := splitAtComment(line)
	return strings.TrimRightFunc(head, unicode.IsSpace) + `\fillinblank{}` + comment
}

func rewriteFillBlankParenthesesLine(line string) string {
	return regexp.MustCompile(`(=[ \t　]*\\?\)?)[ \t　]*（\\quad）[.]?`).ReplaceAllString(line, `$1`+`\fillinblank{}。`)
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

func rewriteSolutionFigurePlacement(input string) string {
	lines := strings.SplitAfter(input, "\n")
	var out []string
	changed := false
	var pendingSolutionFigures []string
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
			block, figures, ok := extractSolutionFiguresFromProblemBlock(lines[i:end])
			if ok {
				out = append(out, block...)
				pendingSolutionFigures = append(pendingSolutionFigures, figures...)
				i = end
				changed = true
				continue
			}
		}
		if len(pendingSolutionFigures) > 0 && strings.HasPrefix(trimmed, `\begin{solution}`) {
			out = append(out, lines[i])
			out = append(out, "\n")
			out = append(out, pendingSolutionFigures...)
			if i+1 < len(lines) && !isBlankLine(lines[i+1]) {
				out = append(out, "\n")
			}
			pendingSolutionFigures = nil
			i++
			changed = true
			continue
		}
		if end, ok := figureBlockEnd(lines, i); ok {
			next := end
			for next < len(lines) && isBlankLine(lines[next]) {
				next++
			}
			if next < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[next]), `\begin{solution}`) && figureBlockContainsSolutionFigure(lines[i:end]) {
				out = append(out, lines[next])
				out = append(out, "\n")
				out = append(out, lines[i:end]...)
				if next+1 < len(lines) && !isBlankLine(lines[next+1]) {
					out = append(out, "\n")
				}
				i = next + 1
				changed = true
				continue
			}
		}
		out = append(out, lines[i])
		i++
	}
	if !changed {
		return input
	}
	return strings.Join(out, "")
}

func extractSolutionFiguresFromProblemBlock(block []string) ([]string, []string, bool) {
	var kept []string
	var figures []string
	changed := false
	for i := 0; i < len(block); {
		if end, ok := figureBlockEnd(block, i); ok && figureBlockContainsSolutionFigure(block[i:end]) {
			figures = append(figures, block[i:end]...)
			i = end
			for i < len(block) && isBlankLine(block[i]) && len(kept) > 0 && isBlankLine(kept[len(kept)-1]) {
				i++
			}
			changed = true
			continue
		}
		kept = append(kept, block[i])
		i++
	}
	return kept, figures, changed
}

func figureBlockContainsSolutionFigure(block []string) bool {
	for _, line := range block {
		if strings.Contains(line, "_solution_fig") || strings.Contains(line, "solution_fig") {
			return true
		}
	}
	return false
}

func rewriteTinyConditionFigures(input string) string {
	lines := strings.SplitAfter(input, "\n")
	var out []string
	inProblem := false
	changed := false
	for _, lineWithNL := range lines {
		line, suffix := splitRewriteLineEnding(lineWithNL)
		trimmed := strings.TrimSpace(line)
		if startsRewriteProblem(trimmed) {
			inProblem = true
		}
		rewritten := line
		if inProblem && startsWithMovableFigureCommand(trimmed) {
			rewritten = enlargeTinyFigureLine(rewritten)
		}
		if rewritten != line {
			changed = true
		}
		out = append(out, rewritten+suffix)
		if strings.HasPrefix(trimmed, `\end{problem}`) {
			inProblem = false
		}
	}
	if !changed {
		return input
	}
	return strings.Join(out, "")
}

func enlargeTinyFigureLine(line string) string {
	cmRe := regexp.MustCompile(`max width=([0-9]+(?:\.[0-9]+)?)cm`)
	line = cmRe.ReplaceAllStringFunc(line, func(match string) string {
		parts := cmRe.FindStringSubmatch(match)
		if len(parts) != 2 {
			return match
		}
		width, err := strconv.ParseFloat(parts[1], 64)
		if err != nil || width >= 4.5 {
			return match
		}
		return `max width=6.0cm`
	})
	linewidthRe := regexp.MustCompile(`max width=0\.([1-4])\\linewidth`)
	line = linewidthRe.ReplaceAllString(line, `max width=0.65\linewidth`)
	return line
}

func rewriteOptionalLabelBlocks(input string) string {
	lines := strings.SplitAfter(input, "\n")
	var out []string
	changed := false
	for i := 0; i < len(lines); {
		line, _ := splitRewriteLineEnding(lines[i])
		if startsRewriteProblem(strings.TrimSpace(line)) {
			block, next := collectRewriteProblemBlock(lines, i)
			rewritten, ok := rewriteOptionalLabelsInProblem(block)
			if ok {
				out = append(out, rewritten...)
				changed = true
			} else {
				out = append(out, block...)
			}
			i = next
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

func collectRewriteProblemBlock(lines []string, start int) ([]string, int) {
	for i := start; i < len(lines); i++ {
		line, _ := splitRewriteLineEnding(lines[i])
		if endsRewriteProblem(strings.TrimSpace(line)) {
			return lines[start : i+1], i + 1
		}
	}
	return lines[start:], len(lines)
}

func rewriteOptionalLabelsInProblem(block []string) ([]string, bool) {
	lines, ok := collectOptionalItemRewriteLines(block)
	if !ok {
		return nil, false
	}
	items := splitOptionalItemRewriteLines(lines)
	if len(items) < 2 {
		return nil, false
	}
	return renderOptionalItemsAsProblems(items), true
}

func collectOptionalItemRewriteLines(block []string) ([]string, bool) {
	var out []string
	changed := false
	inOptionList := false
	for _, lineWithNL := range block {
		line, suffix := splitRewriteLineEnding(lineWithNL)
		trimmed := strings.TrimSpace(line)
		if startsRewriteProblem(trimmed) || endsRewriteProblem(trimmed) {
			continue
		}
		if strings.HasPrefix(trimmed, `\begin{optionlist}`) {
			inOptionList = true
			changed = true
			continue
		}
		if strings.HasPrefix(trimmed, `\end{optionlist}`) {
			inOptionList = false
			changed = true
			continue
		}
		if inOptionList && trimmed == `\textbf{` {
			changed = true
			continue
		}
		if isRewriteChoiceCountOrganizationLine(trimmed) && len(findRewriteOptionalBracketLabels(line)) == 0 {
			changed = true
			continue
		}
		if itemLines, ok := rewriteOptionalLabelLine(line, suffix); ok {
			out = append(out, itemLines...)
			changed = true
			continue
		}
		out = append(out, lineWithNL)
	}
	if !changed {
		return nil, false
	}
	return out, changed
}

func splitOptionalItemRewriteLines(lines []string) [][]string {
	var items [][]string
	var current []string
	var prefix []string
	for _, lineWithNL := range lines {
		line, suffix := splitRewriteLineEnding(lineWithNL)
		if start, end, ok := findRewriteOptionalItemLabel(line); ok {
			if current != nil {
				items = append(items, trimRewriteBlankLines(current))
			}
			current = append([]string{}, trimRewriteBlankLines(prefix)...)
			prefix = nil
			rest := cleanRewriteOptionalItemFirstLine(line[end:])
			if strings.TrimSpace(rest) != "" {
				current = append(current, strings.TrimRight(rest, " \t")+suffix)
			}
			if strings.TrimSpace(line[:start]) != "" {
				// Prefix text before an item label is usually stale formatting such as \textbf{.
				// Keep only non-formatting text by attaching it before the item body.
				prefixText := cleanRewriteOptionalItemFirstLine(line[:start])
				if strings.TrimSpace(prefixText) != "" && !strings.HasPrefix(strings.TrimSpace(prefixText), `\textbf`) {
					current = append([]string{strings.TrimRight(prefixText, " \t") + "\n"}, current...)
				}
			}
			continue
		}
		if current == nil {
			if strings.TrimSpace(line) != "" && strings.TrimSpace(line) != `\textbf{` {
				prefix = append(prefix, lineWithNL)
			}
			continue
		}
		current = append(current, lineWithNL)
	}
	if current != nil {
		items = append(items, trimRewriteBlankLines(current))
	}
	var nonempty [][]string
	for _, item := range items {
		if len(item) > 0 {
			nonempty = append(nonempty, item)
		}
	}
	return nonempty
}

func renderOptionalItemsAsProblems(items [][]string) []string {
	var out []string
	for i, item := range items {
		if i > 0 {
			out = append(out, "\n")
		}
		out = append(out, `\begin{problem}`+"\n")
		out = append(out, item...)
		out = append(out, `\end{problem}`+"\n")
	}
	return out
}

func trimRewriteBlankLines(lines []string) []string {
	start := 0
	for start < len(lines) && strings.TrimSpace(lines[start]) == "" {
		start++
	}
	end := len(lines)
	for end > start && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	return append([]string{}, lines[start:end]...)
}

func findRewriteOptionalItemLabel(line string) (int, int, bool) {
	for start := 0; start < len(line); {
		pos := strings.Index(line[start:], `\item[`)
		if pos < 0 {
			return 0, 0, false
		}
		abs := start + pos
		rest := line[abs:]
		for _, label := range []string{`A`, `B`, `C`, `D`} {
			needle := `\item[\textbf{` + label + `.}]`
			if strings.HasPrefix(rest, needle) {
				return abs, abs + len(needle), true
			}
		}
		start = abs + len(`\item[`)
	}
	return 0, 0, false
}

func cleanRewriteOptionalItemFirstLine(s string) string {
	s = strings.TrimLeft(s, " \t　")
	for strings.HasPrefix(s, "}") {
		s = strings.TrimLeft(s[1:], " \t　")
	}
	return s
}

func countOptionalBracketLabelsInBlock(lines []string) int {
	count := 0
	for _, lineWithNL := range lines {
		line, _ := splitRewriteLineEnding(lineWithNL)
		count += len(findRewriteOptionalBracketLabels(line))
	}
	return count
}

func rewriteOptionalLabelLine(line string, suffix string) ([]string, bool) {
	labels := findRewriteOptionalBracketLabels(line)
	if len(labels) == 0 {
		return nil, false
	}
	var itemLines []string
	lastEnd := 0
	current := ""
	for idx, label := range labels {
		prefix := line[lastEnd:label.start]
		if idx == 0 {
			prefix = stripRewriteChoiceCountPrefix(prefix)
			if strings.TrimSpace(prefix) != "" {
				itemLines = append(itemLines, strings.TrimRight(prefix, " \t")+"\n")
			}
		} else {
			current += prefix
			itemLines = append(itemLines, strings.TrimRight(current, " \t")+"\n")
		}
		current = `\item[\textbf{` + label.label + `.}] `
		lastEnd = label.end
		for lastEnd < len(line) {
			r, size := utf8.DecodeRuneInString(line[lastEnd:])
			if r != ' ' && r != '\t' && r != '　' {
				break
			}
			lastEnd += size
		}
	}
	current += line[lastEnd:]
	itemLines = append(itemLines, strings.TrimRight(current, " \t")+suffix)
	return itemLines, true
}

func stripRewriteChoiceCountPrefix(prefix string) string {
	trimmed := strings.TrimSpace(prefix)
	trimmed = strings.TrimRight(trimmed, ".。")
	trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, `\textbf{`))
	trimmed = strings.TrimSuffix(trimmed, "}")
	if isRewriteChoiceCountOrganizationLine(trimmed) {
		return ""
	}
	return prefix
}

type rewriteOptionalBracketLabel struct {
	start int
	end   int
	label string
}

func findRewriteOptionalBracketLabels(line string) []rewriteOptionalBracketLabel {
	var labels []rewriteOptionalBracketLabel
	for i := 0; i < len(line); {
		if label, ok := readRewriteOptionalBracketLabel(line, i); ok {
			labels = append(labels, label)
			i = label.end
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

func readRewriteOptionalBracketLabel(line string, start int) (rewriteOptionalBracketLabel, bool) {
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
		return rewriteOptionalBracketLabel{
			start: start,
			end:   innerStart + 1 + len(pattern.suffix),
			label: label,
		}, true
	}
	return rewriteOptionalBracketLabel{}, false
}

func rewriteExamOrganizationLines(input string) string {
	lines := strings.SplitAfter(input, "\n")
	var out []string
	changed := false
	for _, lineWithNL := range lines {
		line, suffix := splitRewriteLineEnding(lineWithNL)
		if isRewriteExamOrganizationLine(strings.TrimSpace(line)) {
			changed = true
			continue
		}
		out = append(out, line+suffix)
	}
	if !changed {
		return input
	}
	return strings.Join(out, "")
}

func isRewriteExamOrganizationLine(trimmed string) bool {
	if trimmed == "" || strings.HasPrefix(trimmed, "%") {
		return false
	}
	switch {
	case strings.HasPrefix(trimmed, `\additionalproblemsection`),
		strings.HasPrefix(trimmed, `\referenceproblemsection`),
		strings.HasPrefix(trimmed, `\optionalproblemsection`):
		return true
	case strings.HasPrefix(trimmed, `\section{选作题}`),
		strings.HasPrefix(trimmed, `\section{选考题}`),
		strings.HasPrefix(trimmed, `\section{附加题}`),
		strings.HasPrefix(trimmed, `\section{参考题}`),
		strings.HasPrefix(trimmed, `\section*{选作题}`),
		strings.HasPrefix(trimmed, `\section*{选考题}`),
		strings.HasPrefix(trimmed, `\section*{附加题}`),
		strings.HasPrefix(trimmed, `\section*{参考题}`):
		return true
	case strings.HasPrefix(trimmed, `\subsection*{`) &&
		(strings.Contains(trimmed, "必考题") || strings.Contains(trimmed, "选考题") ||
			strings.Contains(trimmed, "选作题") || strings.Contains(trimmed, "附加题") ||
			strings.Contains(trimmed, "参考题")):
		return true
	case strings.HasPrefix(trimmed, `\noindent\textbf{【选修`),
		strings.HasPrefix(trimmed, `\noindent\textbf{A. 【选修`),
		strings.HasPrefix(trimmed, `\noindent\textbf{B. 【选修`),
		strings.HasPrefix(trimmed, `\noindent\textbf{C. 【选修`),
		strings.HasPrefix(trimmed, `\noindent\textbf{D. 【选修`):
		return true
	case strings.Contains(trimmed, "请考生") && (strings.Contains(trimmed, "任选") || strings.Contains(trimmed, "选做")):
		return true
	case strings.Contains(trimmed, "任选一题") || strings.Contains(trimmed, "选作一题") ||
		strings.Contains(trimmed, "多做") && strings.Contains(trimmed, "计分"):
		return true
	case isRewriteChoiceCountOrganizationLine(trimmed):
		return true
	default:
		return false
	}
}

func isRewriteChoiceCountOrganizationLine(trimmed string) bool {
	trimmed = strings.TrimSpace(strings.TrimRight(trimmed, ".。"))
	switch trimmed {
	case "三选二", "三选一", "二选一", "四选一", "四选二", "二选二", "三选三":
		return true
	default:
		return false
	}
}

func rewriteEnvironmentSpacing(input string) string {
	lines := strings.SplitAfter(input, "\n")
	var out []string
	changed := false
	for i := 0; i < len(lines); i++ {
		out = append(out, lines[i])
		if !isTopLevelEnvironmentEnd(strings.TrimSpace(lines[i])) {
			continue
		}
		if i+1 >= len(lines) || isBlankLine(lines[i+1]) || !isTopLevelEnvironmentBegin(strings.TrimSpace(lines[i+1])) {
			continue
		}
		out = append(out, "\n")
		changed = true
	}
	if !changed {
		return input
	}
	return strings.Join(out, "")
}

func isTopLevelEnvironmentEnd(trimmed string) bool {
	switch trimmed {
	case `\end{problem}`, `\end{answer}`, `\end{solution}`:
		return true
	default:
		return false
	}
}

func isTopLevelEnvironmentBegin(trimmed string) bool {
	return strings.HasPrefix(trimmed, `\begin{problem}`) ||
		strings.HasPrefix(trimmed, `\begin{answer}`) ||
		strings.HasPrefix(trimmed, `\begin{solution}`)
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
