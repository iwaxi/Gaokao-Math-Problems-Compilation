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

var specialPunctuationChangeKinds = []string{
	"inline_math_object_list",
	"text_halfwidth_paren",
	"text_halfwidth_comma",
	"text_halfwidth_semicolon",
	"text_halfwidth_colon",
	"text_halfwidth_question",
	"text_halfwidth_exclamation",
	"inline_math_interval_list",
	"text_bare_interval_list",
}

type specialPunctuationAmbiguity struct {
	path   string
	line   int
	reason string
}

var shanghaiChapterRe = regexp.MustCompile(`\\chapter\{([0-9]{4})年上海卷（秋(文|理)?）\}`)
var proseASCIIStopSpacingRe = regexp.MustCompile(`\\\)[ \t]+\.`)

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
var onlySpecialPunctuation bool
var onlySpecialTextPunctuation bool
var onlySpecialIntervalLists bool
var onlyASCIIStopSpacing bool
var onlyStandaloneConnectors bool
var onlyDisplayOrphanFix bool

func main() {
	root := flag.String("root", "content", "content root or a single TeX file")
	write := flag.Bool("write", false, "write changes to files")
	optionalOnly := flag.Bool("optional-labels-only", false, "rewrite optional A/B/C/D labels or optionlist blocks into separate problems")
	specialPunctuationOnly := flag.Bool("special-punctuation-only", false, "rewrite only deterministic special punctuation cases")
	asciiStopSpacingOnly := flag.Bool("ascii-stop-spacing-only", false, "rewrite only whitespace before prose ASCII periods")
	standaloneConnectorsOnly := flag.Bool("standalone-connectors-only", false, "rewrite only standalone connectors before display/list blocks")
	displayOrphanFixOnly := flag.Bool("display-orphan-fix-only", false, "delete isolated punctuation after display blocks and normalize inline punctuation spacing")
	specialTextPunctuationOnly := flag.Bool("special-text-punctuation-only", false, "rewrite only text punctuation, excluding inline math object lists")
	specialIntervalListsOnly := flag.Bool("special-interval-list-only", false, "rewrite only inline math interval lists")
	specialPunctuationReport := flag.String("special-punctuation-report", "", "write skipped inline-math comma ambiguities as TSV")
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
	onlySpecialPunctuation = *specialPunctuationOnly
	onlySpecialTextPunctuation = *specialTextPunctuationOnly
	onlySpecialIntervalLists = *specialIntervalListsOnly
	onlyASCIIStopSpacing = *asciiStopSpacingOnly
	onlyStandaloneConnectors = *standaloneConnectorsOnly
	onlyDisplayOrphanFix = *displayOrphanFixOnly
	if *specialPunctuationReport != "" && !onlySpecialPunctuation && !onlySpecialTextPunctuation && !onlySpecialIntervalLists {
		exitRewriteErr(fmt.Errorf("-special-punctuation-report requires a special punctuation only mode"))
	}

	files, err := collectRewriteFiles(*root)
	if err != nil {
		exitRewriteErr(err)
	}

	backupRoot := ""
	var changes []rewriteChange
	var changedFiles []string
	var ambiguities []specialPunctuationAmbiguity
	for _, file := range files {
		originalBytes, err := os.ReadFile(file)
		if err != nil {
			exitRewriteErr(err)
		}
		original := string(originalBytes)
		if onlySpecialPunctuation || onlySpecialTextPunctuation || onlySpecialIntervalLists {
			ambiguities = append(ambiguities, collectSpecialPunctuationAmbiguities(file, original)...)
		}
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
	if (onlySpecialPunctuation || onlySpecialTextPunctuation || onlySpecialIntervalLists) && *specialPunctuationReport != "" {
		if err := writeSpecialPunctuationReport(*specialPunctuationReport, ambiguities); err != nil {
			exitRewriteErr(err)
		}
	}

	sort.Strings(changedFiles)
	fmt.Printf("scanned_files=%d\n", len(files))
	fmt.Printf("changed_files=%d\n", len(changedFiles))
	fmt.Printf("changes=%d\n", len(changes))
	if onlySpecialPunctuation || onlySpecialTextPunctuation || onlySpecialIntervalLists {
		kindCounts := make(map[string]int, len(specialPunctuationChangeKinds))
		for _, change := range changes {
			kindCounts[change.kind]++
		}
		for _, kind := range specialPunctuationChangeKinds {
			fmt.Printf("%s=%d\n", kind, kindCounts[kind])
		}
		fmt.Printf("ambiguity_count=%d\n", len(ambiguities))
	}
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
	if onlyASCIIStopSpacing {
		return rewriteProseASCIIStopSpacing(path, input)
	}
	if onlyStandaloneConnectors {
		return rewriteStandaloneConnectorParagraphsWithChanges(path, input)
	}
	if onlyDisplayOrphanFix {
		return rewriteDisplayOrphanFix(path, input)
	}
	if onlySpecialPunctuation {
		return rewriteSpecialPunctuationFile(path, input)
	}
	if onlySpecialTextPunctuation {
		return rewriteSpecialTextPunctuationFile(path, input)
	}
	if onlySpecialIntervalLists {
		return rewriteSpecialIntervalListsFile(path, input)
	}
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
	rewrittenOutput = recordRewriteStage(path, rewrittenOutput, rewriteStandaloneConnectorParagraphs, "standalone_connector_paragraph", "standalone connector before display/list", "connector joined to preceding prose paragraph", &changes)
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
	rewrittenOutput = recordRewriteStage(path, rewrittenOutput, func(input string) string {
		rewritten, _ := rewriteProseASCIIStopSpacing(path, input)
		return rewritten
	}, "ascii_stop_spacing", "space before prose ASCII period", "no breakable space before prose ASCII period", &changes)
	return rewrittenOutput, changes
}

// rewriteProseASCIIStopSpacing removes only whitespace between an inline-math
// closing delimiter and a prose ASCII period.  The pattern is deliberately
// narrow: decimal points, URLs, image paths, command arguments, math content,
// and comments do not contain the closing-delimiter boundary and remain
// untouched.  A line-level change report keeps the normal rewrite audit
// format while allowing callers to apply this deterministic normalization.
func rewriteProseASCIIStopSpacing(path, input string) (string, []rewriteChange) {
	lines := strings.SplitAfter(input, "\n")
	var out strings.Builder
	var changes []rewriteChange
	for i, lineWithNL := range lines {
		line, suffix := splitRewriteLineEnding(lineWithNL)
		comment := strings.IndexByte(line, '%')
		if comment >= 0 && isEscaped(line, comment) {
			comment = -1
		}
		code := line
		commentText := ""
		if comment >= 0 {
			code, commentText = line[:comment], line[comment:]
		}
		rewrittenCode := proseASCIIStopSpacingRe.ReplaceAllString(code, `\).`)
		rewritten := rewrittenCode + commentText
		if rewritten != line {
			changes = append(changes, rewriteChange{
				kind:   "ascii_stop_spacing",
				path:   path,
				line:   i + 1,
				before: line,
				after:  rewritten,
			})
		}
		out.WriteString(rewritten)
		out.WriteString(suffix)
	}
	return out.String(), changes
}

// rewriteSpecialPunctuationFile is the isolated deterministic pass used by
// -special-punctuation-only. It intentionally does not call any default
// rewrite stage; only the explicitly safe change kinds are recorded.
func rewriteSpecialPunctuationFile(path, input string) (string, []rewriteChange) {
	inlineIntervalRewritten := rewriteSpecialInlineMathObjectListsMode(input, true)
	intervalRewritten := rewriteSpecialBareIntervalLists(inlineIntervalRewritten)
	listRewritten := rewriteSpecialInlineMathObjectLists(intervalRewritten)
	textRewritten := rewriteSpecialTextParentheses(listRewritten)
	commaRewritten := rewriteSpecialTextPunctuation(textRewritten, ',', '，')
	semicolonRewritten := rewriteSpecialTextPunctuation(commaRewritten, ';', '；')
	colonRewritten := rewriteSpecialTextPunctuation(semicolonRewritten, ':', '：')
	questionRewritten := rewriteSpecialTextPunctuation(colonRewritten, '?', '？')
	exclamationRewritten := rewriteSpecialTextPunctuation(questionRewritten, '!', '！')
	changes := make([]rewriteChange, 0)
	changes = appendSpecialPunctuationLineChanges(changes, path, input, inlineIntervalRewritten, "inline_math_interval_list")
	changes = appendSpecialPunctuationLineChanges(changes, path, inlineIntervalRewritten, intervalRewritten, "text_bare_interval_list")
	changes = appendSpecialPunctuationLineChanges(changes, path, intervalRewritten, listRewritten, "inline_math_object_list")
	changes = appendSpecialPunctuationLineChanges(changes, path, listRewritten, textRewritten, "text_halfwidth_paren")
	changes = appendSpecialPunctuationLineChanges(changes, path, textRewritten, commaRewritten, "text_halfwidth_comma")
	changes = appendSpecialPunctuationLineChanges(changes, path, commaRewritten, semicolonRewritten, "text_halfwidth_semicolon")
	changes = appendSpecialPunctuationLineChanges(changes, path, semicolonRewritten, colonRewritten, "text_halfwidth_colon")
	changes = appendSpecialPunctuationLineChanges(changes, path, colonRewritten, questionRewritten, "text_halfwidth_question")
	changes = appendSpecialPunctuationLineChanges(changes, path, questionRewritten, exclamationRewritten, "text_halfwidth_exclamation")
	return exclamationRewritten, changes
}

func rewriteSpecialTextPunctuationFile(path, input string) (string, []rewriteChange) {
	textRewritten := rewriteSpecialTextParentheses(input)
	commaRewritten := rewriteSpecialTextPunctuation(textRewritten, ',', '，')
	semicolonRewritten := rewriteSpecialTextPunctuation(commaRewritten, ';', '；')
	colonRewritten := rewriteSpecialTextPunctuation(semicolonRewritten, ':', '：')
	questionRewritten := rewriteSpecialTextPunctuation(colonRewritten, '?', '？')
	exclamationRewritten := rewriteSpecialTextPunctuation(questionRewritten, '!', '！')
	changes := make([]rewriteChange, 0)
	changes = appendSpecialPunctuationLineChanges(changes, path, input, textRewritten, "text_halfwidth_paren")
	changes = appendSpecialPunctuationLineChanges(changes, path, textRewritten, commaRewritten, "text_halfwidth_comma")
	changes = appendSpecialPunctuationLineChanges(changes, path, commaRewritten, semicolonRewritten, "text_halfwidth_semicolon")
	changes = appendSpecialPunctuationLineChanges(changes, path, semicolonRewritten, colonRewritten, "text_halfwidth_colon")
	changes = appendSpecialPunctuationLineChanges(changes, path, colonRewritten, questionRewritten, "text_halfwidth_question")
	changes = appendSpecialPunctuationLineChanges(changes, path, questionRewritten, exclamationRewritten, "text_halfwidth_exclamation")
	return exclamationRewritten, changes
}

func rewriteSpecialIntervalListsFile(path, input string) (string, []rewriteChange) {
	inlineRewritten := rewriteSpecialInlineMathObjectListsMode(input, true)
	rewritten := rewriteSpecialBareIntervalLists(inlineRewritten)
	changes := appendSpecialPunctuationLineChanges(nil, path, input, inlineRewritten, "inline_math_interval_list")
	changes = appendSpecialPunctuationLineChanges(changes, path, inlineRewritten, rewritten, "text_bare_interval_list")
	return rewritten, changes
}

func collectSpecialPunctuationAmbiguities(path, input string) []specialPunctuationAmbiguity {
	lines := strings.SplitAfter(input, "\n")
	rows := make([]specialPunctuationAmbiguity, 0)
	mode := mathNone
	commandState := specialCommandGroupState{}
	for lineIndex, lineWithNL := range lines {
		line, _ := splitRewriteLineEnding(lineWithNL)
		code, _ := splitAtComment(line)
		for i := 0; i < len(code); {
			if commandState.pending {
				next, handled := consumePendingSpecialCommandArgument(code[i:], &commandState)
				if handled {
					i += next
					if i >= len(code) {
						break
					}
					continue
				}
			}
			if commandState.active() {
				next, ok := consumeSpecialCommandGroup(code, i, &commandState)
				i = next
				if !ok {
					break
				}
				commandState.stack = commandState.stack[:0]
				i += consumeSpecialCommandArguments(code[i:], &commandState)
				continue
			}
			if mode != mathNone {
				next, ok := findMathEnd(code[i:], mode)
				if !ok {
					break
				}
				i += next
				mode = mathNone
				continue
			}
			if strings.HasPrefix(code[i:], `\(`) {
				closeOffset := strings.Index(code[i+len(`\(`):], `\)`)
				if closeOffset < 0 {
					mode = mathInlineParen
					break
				}
				bodyStart := i + len(`\(`)
				bodyEnd := bodyStart + closeOffset
				body := code[bodyStart:bodyEnd]
				if strings.Contains(body, ",") {
					if _, rewritten := rewriteSimpleMathObjectListBody(body); !rewritten {
						rows = append(rows, specialPunctuationAmbiguity{
							path:   path,
							line:   lineIndex + 1,
							reason: classifySpecialPunctuationAmbiguity(body),
						})
					}
				}
				i = bodyEnd + len(`\)`)
				continue
			}
			if code[i] == '\\' {
				if next, math, openingLen := findMathStart(code[i:]); next == 0 && openingLen > 0 {
					i += openingLen
					mode = math
					continue
				}
				i += consumeSpecialCommandInvocation(code[i:], &commandState)
				continue
			}
			if code[i] == '$' {
				if strings.HasPrefix(code[i:], "$$") {
					i += 2
					mode = mathDoubleDollar
				} else {
					i++
					mode = mathDollar
				}
				continue
			}
			_, size := utf8.DecodeRuneInString(code[i:])
			i += size
		}
	}
	return rows
}

func writeSpecialPunctuationReport(path string, rows []specialPunctuationAmbiguity) error {
	sortedRows := append([]specialPunctuationAmbiguity(nil), rows...)
	sort.SliceStable(sortedRows, func(i, j int) bool {
		if sortedRows[i].path != sortedRows[j].path {
			return sortedRows[i].path < sortedRows[j].path
		}
		if sortedRows[i].line != sortedRows[j].line {
			return sortedRows[i].line < sortedRows[j].line
		}
		return sortedRows[i].reason < sortedRows[j].reason
	})
	var report strings.Builder
	report.WriteString("content_path\tline\treason\n")
	for _, row := range sortedRows {
		report.WriteString(row.path)
		report.WriteByte('\t')
		report.WriteString(strconv.Itoa(row.line))
		report.WriteByte('\t')
		report.WriteString(row.reason)
		report.WriteByte('\n')
	}
	dir := filepath.Dir(path)
	if dir != "." {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
	}
	return os.WriteFile(path, []byte(report.String()), 0644)
}

var (
	specialCoordinateAmbiguityRe = regexp.MustCompile(`^\(\s*[+-]?(?:\d+(?:\.\d+)?|\.\d+)\s*,\s*[+-]?(?:\d+(?:\.\d+)?|\.\d+)\s*\)$`)
	specialIntervalAmbiguityRe   = regexp.MustCompile(`^[\[(]\s*[+-]?(?:\d+(?:\.\d+)?|\.\d+)\s*,\s*[+-]?(?:\d+(?:\.\d+)?|\.\d+)\s*[\])]$`)
	specialFunctionAmbiguityRe   = regexp.MustCompile(`(?:[[:alpha:]]|\\[[:alpha:]]+)\s*\([^)]*,[^)]*\)`)
	specialNumericPairRe         = regexp.MustCompile(`^[+-]?(?:\d+(?:\.\d+)?|\.\d+)\s*,\s*[+-]?(?:\d+(?:\.\d+)?|\.\d+)$`)
	specialCommaSpaceRe          = regexp.MustCompile(`,[ \t]+`)
)

func classifySpecialPunctuationAmbiguity(body string) string {
	trimmed := strings.TrimSpace(body)
	if specialThousandsNumberRe.MatchString(trimmed) {
		return "numeric_thousands"
	}
	if specialCoordinateAmbiguityRe.MatchString(trimmed) {
		return "coordinate"
	}
	if specialIntervalAmbiguityRe.MatchString(trimmed) {
		return "interval"
	}
	if specialFunctionAmbiguityRe.MatchString(trimmed) {
		return "function"
	}
	if strings.Contains(trimmed, `\{`) && strings.Contains(trimmed, `\}`) ||
		strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") {
		return "set"
	}
	if specialNumericPairRe.MatchString(trimmed) {
		return "numeric_pair"
	}
	if !specialCommaSpaceRe.MatchString(body) {
		return "no_comma_space"
	}
	return "general_math"
}

func rewriteSpecialInlineMathObjectLists(input string) string {
	return rewriteSpecialInlineMathObjectListsMode(input, false)
}

func rewriteSpecialIntervalLists(input string) string {
	return rewriteSpecialBareIntervalLists(rewriteSpecialInlineMathObjectListsMode(input, true))
}

var bareNumericIntervalEndpointRe = regexp.MustCompile(`[+-]?(?:\d+(?:\.\d+)?|\.\d+)`)

type bareIntervalReplacement struct {
	start int
	end   int
	text  string
}

// rewriteSpecialBareIntervalLists wraps runs of at least two bare numeric
// intervals in independent inline math spans. Command arguments, comments,
// paths, URLs, and existing math are copied unchanged.
func rewriteSpecialBareIntervalLists(input string) string {
	lines := strings.SplitAfter(input, "\n")
	var out strings.Builder
	mode := mathNone
	commandState := specialCommandGroupState{}
	for _, lineWithNL := range lines {
		line, suffix := splitRewriteLineEnding(lineWithNL)
		code, comment := splitAtComment(line)
		rewritten := rewriteSpecialBareIntervalListLine(code, &mode, &commandState)
		out.WriteString(rewritten)
		out.WriteString(comment)
		out.WriteString(suffix)
	}
	return out.String()
}

func rewriteSpecialBareIntervalListLine(code string, mode *mathMode, commandState *specialCommandGroupState) string {
	replacements := make([]bareIntervalReplacement, 0)
	for i := 0; i < len(code); {
		if commandState.pending {
			next, handled := consumePendingSpecialCommandArgument(code[i:], commandState)
			if handled {
				i += next
				continue
			}
		}
		if commandState.active() {
			next, ok := consumeSpecialCommandGroup(code, i, commandState)
			i = next
			if !ok {
				break
			}
			commandState.stack = commandState.stack[:0]
			i += consumeSpecialCommandArguments(code[i:], commandState)
			continue
		}
		if *mode != mathNone {
			next, ok := findMathEnd(code[i:], *mode)
			if !ok {
				break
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
			i += consumeSpecialCommandInvocation(code[i:], commandState)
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
		if end, ok := parseBareNumericInterval(code, i); ok && !specialBarePathAt(code, i) {
			if runEnd, tokens, count := parseBareNumericIntervalRunTokens(code, i, end); count >= 2 {
				replacements = append(replacements, bareIntervalReplacement{start: i, end: runEnd, text: strings.Join(tokens, "")})
				i = runEnd
				continue
			}
		}
		_, size := utf8.DecodeRuneInString(code[i:])
		i += size
	}
	if len(replacements) == 0 {
		return code
	}
	var out strings.Builder
	pos := 0
	for _, replacement := range replacements {
		out.WriteString(code[pos:replacement.start])
		out.WriteString(replacement.text)
		pos = replacement.end
	}
	out.WriteString(code[pos:])
	return out.String()
}

func parseBareNumericIntervalRunTokens(code string, firstStart, firstEnd int) (int, []string, int) {
	tokens := []string{wrapBareIntervalToken(code[firstStart:firstEnd])}
	intervalCount := 1
	pos := firstEnd
	for {
		kind, next := nextBareIntervalWithSeparator(code, pos)
		if next < 0 {
			break
		}
		nextEnd, ok := parseBareNumericInterval(code, next)
		if !ok || specialBarePathAt(code, next) {
			break
		}
		if kind == "ellipsis" {
			tokens = append(tokens, "，", bareEllipsisText(code[pos:next]), "，")
		} else {
			tokens = append(tokens, "，")
		}
		tokens = append(tokens, wrapBareIntervalToken(code[next:nextEnd]))
		intervalCount++
		pos = nextEnd
	}
	return pos, tokens, intervalCount
}

func wrapBareIntervalToken(token string) string {
	token = strings.NewReplacer("［", "[", "（", "(", "）", ")", "］", "]").Replace(token)
	return `\(` + token + `\)`
}

func nextBareIntervalWithSeparator(code string, end int) (string, int) {
	i := end
	hadSpace := false
	for i < len(code) {
		r, size := utf8.DecodeRuneInString(code[i:])
		if !unicode.IsSpace(r) {
			break
		}
		hadSpace = true
		i += size
	}
	if hadSpace && i < len(code) {
		r, _ := utf8.DecodeRuneInString(code[i:])
		if r == '[' || r == '(' || r == '［' || r == '（' {
			return "comma", i
		}
	}
	if i < len(code) && code[i] == ',' {
		i++
		for i < len(code) {
			r, size := utf8.DecodeRuneInString(code[i:])
			if !unicode.IsSpace(r) {
				break
			}
			i += size
		}
		if !strings.HasPrefix(code[i:], "…") && !strings.HasPrefix(code[i:], "...") && !strings.HasPrefix(code[i:], `\dots`) && !strings.HasPrefix(code[i:], `\cdots`) {
			return "comma", i
		}
	}
	if i < len(code) && strings.HasPrefix(code[i:], "，") {
		i += len("，")
		for i < len(code) {
			r, size := utf8.DecodeRuneInString(code[i:])
			if !unicode.IsSpace(r) {
				break
			}
			i += size
		}
		if !strings.HasPrefix(code[i:], "…") && !strings.HasPrefix(code[i:], "...") && !strings.HasPrefix(code[i:], `\dots`) && !strings.HasPrefix(code[i:], `\cdots`) {
			return "comma", i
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
	} else {
		return "", -1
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
	return "ellipsis", i
}

func bareEllipsisText(s string) string {
	for _, marker := range []string{"\\cdots", "\\dots", "...", "……", "…"} {
		if strings.Contains(s, marker) {
			return marker
		}
	}
	return "…"
}

func parseBareNumericIntervalRun(code string, firstStart, firstEnd int) (int, int) {
	count := 1
	end := firstEnd
	for {
		next := nextBareIntervalStart(code, end)
		if next < 0 {
			break
		}
		nextEnd, ok := parseBareNumericInterval(code, next)
		if !ok || specialBarePathAt(code, next) {
			break
		}
		count++
		end = nextEnd
	}
	return end, count
}

func nextBareIntervalStart(code string, end int) int {
	i := end
	space := false
	for i < len(code) {
		r, size := utf8.DecodeRuneInString(code[i:])
		if unicode.IsSpace(r) {
			space = true
			i += size
			continue
		}
		break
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
		return i
	}
	if space {
		return i
	}
	return -1
}

func parseBareNumericInterval(code string, start int) (int, bool) {
	if start >= len(code) {
		return 0, false
	}
	left, leftSize := utf8.DecodeRuneInString(code[start:])
	if left != '[' && left != '(' && left != '［' && left != '（' {
		return 0, false
	}
	i := start + leftSize
	for i < len(code) && isBareIntervalSpace(code[i]) {
		i++
	}
	match := bareNumericIntervalEndpointRe.FindStringIndex(code[i:])
	if match == nil || match[0] != 0 {
		return 0, false
	}
	i += match[1]
	for i < len(code) && isBareIntervalSpace(code[i]) {
		i++
	}
	if i >= len(code) || code[i] != ',' {
		return 0, false
	}
	i++
	for i < len(code) && isBareIntervalSpace(code[i]) {
		i++
	}
	match = bareNumericIntervalEndpointRe.FindStringIndex(code[i:])
	if match == nil || match[0] != 0 {
		return 0, false
	}
	i += match[1]
	for i < len(code) && isBareIntervalSpace(code[i]) {
		i++
	}
	right, rightSize := utf8.DecodeRuneInString(code[i:])
	if !isBareIntervalRight(right) {
		return 0, false
	}
	// A parenthesized numeric pair is a coordinate; intervals with a
	// parenthesized left endpoint must have a closing square bracket.
	if (left == '(' || left == '（') && (right == ')' || right == '）') {
		return 0, false
	}
	after := i + rightSize
	if after < len(code) && isASCIIDigit(code[after]) {
		return 0, false
	}
	return after, true
}

func isBareIntervalSpace(b byte) bool { return b == ' ' || b == '\t' }

func isBareIntervalRight(r rune) bool {
	return r == ')' || r == ']' || r == '）' || r == '］'
}

func rewriteSpecialInlineMathObjectListsMode(input string, intervalOnly bool) string {
	lines := strings.SplitAfter(input, "\n")
	var out strings.Builder
	mode := mathNone
	commandState := specialCommandGroupState{}
	for _, lineWithNL := range lines {
		line, suffix := splitRewriteLineEnding(lineWithNL)
		code, comment := splitAtComment(line)
		out.WriteString(rewriteSpecialInlineMathObjectListLine(code, &mode, &commandState, intervalOnly))
		out.WriteString(comment)
		out.WriteString(suffix)
	}
	return out.String()
}

func rewriteSpecialInlineMathObjectListLine(code string, mode *mathMode, commandState *specialCommandGroupState, intervalOnly bool) string {
	var out strings.Builder
	for i := 0; i < len(code); {
		if commandState.pending {
			next, handled := consumePendingSpecialCommandArgument(code[i:], commandState)
			if handled {
				out.WriteString(code[i : i+next])
				i += next
				if i >= len(code) {
					return out.String()
				}
				continue
			}
		}
		if commandState.active() {
			next, ok := consumeSpecialCommandGroup(code, i, commandState)
			out.WriteString(code[i:next])
			i = next
			if !ok {
				return out.String()
			}
			commandState.stack = commandState.stack[:0]
			next += consumeSpecialCommandArguments(code[next:], commandState)
			if next > i {
				out.WriteString(code[i:next])
				i = next
			}
			continue
		}
		if *mode != mathNone {
			next, ok := findMathEnd(code[i:], *mode)
			if !ok {
				out.WriteString(code[i:])
				return out.String()
			}
			out.WriteString(code[i : i+next])
			i += next
			*mode = mathNone
			continue
		}
		if strings.HasPrefix(code[i:], `\(`) {
			closeOffset := strings.Index(code[i+len(`\(`):], `\)`)
			if closeOffset < 0 {
				out.WriteString(code[i:])
				*mode = mathInlineParen
				return out.String()
			}
			bodyStart := i + len(`\(`)
			bodyEnd := bodyStart + closeOffset
			body := code[bodyStart:bodyEnd]
			rewritten, ok := rewriteSimpleMathObjectListBody(body)
			if intervalOnly {
				rewritten, ok = rewriteIntervalMathObjectListBody(body)
			}
			if ok {
				out.WriteString(rewritten)
			} else {
				out.WriteString(code[i : bodyEnd+len(`\)`)])
			}
			i = bodyEnd + len(`\)`)
			continue
		}
		if code[i] == '\\' {
			if next, math, openingLen := findMathStart(code[i:]); next == 0 && openingLen > 0 {
				out.WriteString(code[i : i+openingLen])
				i += openingLen
				*mode = math
				continue
			}
			size := consumeSpecialCommandInvocation(code[i:], commandState)
			out.WriteString(code[i : i+size])
			i += size
			continue
		}
		if code[i] == '$' {
			if strings.HasPrefix(code[i:], "$$") {
				out.WriteString("$$")
				i += 2
				*mode = mathDoubleDollar
			} else {
				out.WriteByte('$')
				i++
				*mode = mathDollar
			}
			continue
		}
		_, size := utf8.DecodeRuneInString(code[i:])
		out.WriteString(code[i : i+size])
		i += size
	}
	return out.String()
}

func rewriteSimpleMathObjectListBody(body string) (string, bool) {
	parts, hasTopLevelComma, safe := splitTopLevelMathCommaParts(body)
	if !hasTopLevelComma {
		trimmed := strings.TrimSpace(body)
		if trimmed == body || !isSimpleMathObject(trimmed) {
			return "", false
		}
		return `\(` + trimmed + `\)`, true
	}
	if !safe {
		return "", false
	}
	return `\(` + strings.Join(parts, `\)，\(`) + `\)`, true
}

func rewriteIntervalMathObjectListBody(body string) (string, bool) {
	parts, hasTopLevelComma, safe := splitTopLevelMathCommaParts(body)
	if !hasTopLevelComma || !safe || len(parts) < 2 {
		return "", false
	}
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed == `\dots` || trimmed == `\cdots` {
			continue
		}
		if !specialIntervalAmbiguityRe.MatchString(trimmed) {
			return "", false
		}
	}
	return `\(` + strings.Join(parts, `\)，\(`) + `\)`, true
}

// splitTopLevelMathCommaParts finds commas that separate top-level math
// objects. Delimiters and TeX environments protect commas in coordinates,
// function arguments, sets, matrices, and command arguments.
func splitTopLevelMathCommaParts(body string) ([]string, bool, bool) {
	parts := make([]string, 0)
	start := 0
	stack := make([]byte, 0, 8)
	envStack := make([]string, 0, 2)
	hasTopLevelComma := false
	for i := 0; i < len(body); {
		if body[i] == '\\' {
			if token, open, close, size := namedMathDelimiter(body[i:]); size > 0 {
				if open && close {
					if len(stack) > 0 && stack[len(stack)-1] == token {
						stack = stack[:len(stack)-1]
					} else {
						stack = append(stack, token)
					}
				} else if open {
					stack = append(stack, token)
				} else if close {
					if len(stack) == 0 || stack[len(stack)-1] != token {
						return nil, hasTopLevelComma, false
					}
					stack = stack[:len(stack)-1]
				}
				i += size
				continue
			}
			if strings.HasPrefix(body[i:], `\begin{`) || strings.HasPrefix(body[i:], `\end{`) {
				isBegin := strings.HasPrefix(body[i:], `\begin{`)
				nameStart := i + len(`\begin{`)
				if !isBegin {
					nameStart = i + len(`\end{`)
				}
				nameEnd := strings.IndexByte(body[nameStart:], '}')
				if nameEnd < 0 {
					return nil, strings.Contains(body[i:], ","), false
				}
				nameEnd += nameStart
				name := body[nameStart:nameEnd]
				if isBegin {
					envStack = append(envStack, name)
				} else if len(envStack) == 0 || envStack[len(envStack)-1] != name {
					return nil, strings.Contains(body[i:], ","), false
				} else {
					envStack = envStack[:len(envStack)-1]
				}
				i = nameEnd + 1
				continue
			}
			if i+1 < len(body) {
				switch body[i+1] {
				case '{', '[', '(':
					stack = append(stack, matchingMathDelimiter(body[i+1]))
					i += 2
					continue
				case '}', ']', ')':
					if len(stack) == 0 || stack[len(stack)-1] != body[i+1] {
						return nil, hasTopLevelComma, false
					}
					stack = stack[:len(stack)-1]
					i += 2
					continue
				}
			}
			size := texCommandSize(body[i:])
			if size > 0 {
				i += size
				continue
			}
		}
		switch body[i] {
		case '{', '[', '(':
			if body[i] == '[' && looksLikeNumericIntervalStart(body[i:]) {
				stack = append(stack, 10)
			} else if body[i] == '(' && looksLikeNumericIntervalStart(body[i:]) {
				stack = append(stack, 11)
			} else {
				stack = append(stack, matchingMathDelimiter(body[i]))
			}
		case '}', ']', ')':
			if len(stack) == 0 || !mathDelimiterCloses(stack[len(stack)-1], body[i]) {
				return nil, hasTopLevelComma, false
			}
			stack = stack[:len(stack)-1]
		case ',':
			if len(stack) == 0 && len(envStack) == 0 {
				hasTopLevelComma = true
				parts = append(parts, strings.TrimSpace(body[start:i]))
				start = i + 1
			}
		}
		i++
	}
	if len(stack) != 0 || len(envStack) != 0 {
		return nil, hasTopLevelComma, false
	}
	if !hasTopLevelComma {
		return nil, false, true
	}
	parts = append(parts, strings.TrimSpace(body[start:]))
	for _, part := range parts {
		if part == "" {
			return nil, true, false
		}
	}
	if specialThousandsNumberRe.MatchString(strings.TrimSpace(body)) ||
		(len(parts) == 2 && specialNumericPairRe.MatchString(strings.Join(parts, ","))) {
		return nil, true, false
	}
	return parts, true, true
}

func mathDelimiterCloses(expected byte, close byte) bool {
	if expected == 10 || expected == 11 {
		return close == ')' || close == ']'
	}
	return expected == close
}

func looksLikeNumericIntervalStart(s string) bool {
	if len(s) < 3 || (s[0] != '[' && s[0] != '(') {
		return false
	}
	i := 1
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	digits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
		digits++
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			digits++
		}
	}
	if digits == 0 {
		return false
	}
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i < len(s) && s[i] == ','
}

func namedMathDelimiter(s string) (token byte, open, close bool, size int) {
	if strings.HasPrefix(s, `\|`) {
		return 9, true, true, 2
	}
	size = texCommandSize(s)
	if size == 0 {
		return 0, false, false, 0
	}
	name := strings.TrimPrefix(s[:size], `\`)
	for _, pair := range []struct {
		left, right string
		token       byte
	}{
		{"langle", "rangle", 1}, {"lbrace", "rbrace", 2}, {"lbrack", "rbrack", 3},
		{"lparen", "rparen", 4}, {"lfloor", "rfloor", 5}, {"lceil", "rceil", 6},
		{"lvert", "rvert", 7}, {"lVert", "rVert", 8},
	} {
		if name == pair.left {
			return pair.token, true, false, size
		}
		if name == pair.right {
			return pair.token, false, true, size
		}
	}
	if name == "vert" {
		return 7, true, true, size
	}
	if name == "Vert" {
		return 8, true, true, size
	}
	return 0, false, false, 0
}

func matchingMathDelimiter(open byte) byte {
	switch open {
	case '{':
		return '}'
	case '[':
		return ']'
	default:
		return ')'
	}
}

var simpleMathObjectRe = regexp.MustCompile(`^[A-Z](?:_(?:[0-9]+|\{[0-9]+\}))?'*(?:[A-Z](?:_(?:[0-9]+|\{[0-9]+\}))?'*)*$`)

var specialThousandsNumberRe = regexp.MustCompile(`^[+-]?\d{1,3}(?:,\d{3})+$`)

func isSimpleMathObject(s string) bool {
	return simpleMathObjectRe.MatchString(s)
}

func appendSpecialPunctuationLineChanges(changes []rewriteChange, path, before, after, kind string) []rewriteChange {
	beforeLines := strings.SplitAfter(before, "\n")
	afterLines := strings.SplitAfter(after, "\n")
	for i := 0; i < len(beforeLines) && i < len(afterLines); i++ {
		if beforeLines[i] == afterLines[i] {
			continue
		}
		beforeLine, _ := splitRewriteLineEnding(beforeLines[i])
		afterLine, _ := splitRewriteLineEnding(afterLines[i])
		changes = append(changes, rewriteChange{
			kind:   kind,
			path:   path,
			line:   i + 1,
			before: beforeLine,
			after:  afterLine,
		})
	}
	return changes
}

// rewriteSpecialTextParentheses converts only same-line, complete text pairs
// whose visible body contains Han text. Math spans, comments, and command
// arguments are copied byte-for-byte.
func rewriteSpecialTextParentheses(input string) string {
	lines := strings.SplitAfter(input, "\n")
	var out strings.Builder
	mode := mathNone
	commandState := specialCommandGroupState{}
	for _, lineWithNL := range lines {
		line, suffix := splitRewriteLineEnding(lineWithNL)
		code, comment := splitAtComment(line)
		out.WriteString(rewriteSpecialTextLine(code, &mode, &commandState))
		out.WriteString(comment)
		out.WriteString(suffix)
	}
	return out.String()
}

type specialTextParenFrame struct {
	open       int
	visibleHan bool
	protected  bool
}

func rewriteSpecialTextLine(code string, mode *mathMode, commandState *specialCommandGroupState) string {
	frames := make([]specialTextParenFrame, 0)
	replace := make(map[int]bool)
	for i := 0; i < len(code); {
		if commandState.pending {
			next, handled := consumePendingSpecialCommandArgument(code[i:], commandState)
			if handled {
				i += next
				if i >= len(code) {
					break
				}
				continue
			}
		}
		if commandState.active() {
			next, ok := consumeSpecialCommandGroup(code, i, commandState)
			i = next
			if !ok {
				break
			}
			commandState.stack = commandState.stack[:0]
			next += consumeSpecialCommandArguments(code[next:], commandState)
			if next > i {
				i = next
			}
			continue
		}
		if *mode != mathNone {
			next, ok := findMathEnd(code[i:], *mode)
			if !ok {
				break
			}
			i += next
			*mode = mathNone
			continue
		}

		if code[i] == '\\' {
			if next, math, openingLen := findMathStart(code[i:]); next == 0 && openingLen > 0 {
				i += openingLen
				*mode = math
				continue
			}
			end := consumeSpecialCommandInvocation(code[i:], commandState)
			i += end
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

		r, size := utf8.DecodeRuneInString(code[i:])
		if r == '(' {
			frames = append(frames, specialTextParenFrame{
				open:      i,
				protected: specialInlineFormulaTailAt(code, i) || specialBarePathAt(code, i),
			})
			i += size
			continue
		}
		if r == ')' {
			if len(frames) > 0 {
				frame := frames[len(frames)-1]
				frames = frames[:len(frames)-1]
				if frame.visibleHan && !frame.protected {
					replace[frame.open] = true
					replace[i] = true
				}
			}
			i += size
			continue
		}
		if unicode.In(r, unicode.Han) {
			for j := range frames {
				frames[j].visibleHan = true
			}
		}
		i += size
	}
	if len(replace) == 0 {
		return code
	}
	var out strings.Builder
	for i := 0; i < len(code); {
		r, size := utf8.DecodeRuneInString(code[i:])
		if replace[i] {
			if r == '(' {
				out.WriteRune('（')
			} else {
				out.WriteRune('）')
			}
		} else {
			out.WriteString(code[i : i+size])
		}
		i += size
	}
	return out.String()
}

func rewriteSpecialTextPunctuation(input string, target byte, replacement rune) string {
	lines := strings.SplitAfter(input, "\n")
	var out strings.Builder
	mode := mathNone
	commandState := specialCommandGroupState{}
	for _, lineWithNL := range lines {
		line, suffix := splitRewriteLineEnding(lineWithNL)
		code, comment := splitAtComment(line)
		allowLineEndMathSeparator := comment == ""
		out.WriteString(rewriteSpecialTextPunctuationLine(code, &mode, &commandState, target, replacement, allowLineEndMathSeparator))
		out.WriteString(comment)
		out.WriteString(suffix)
	}
	return out.String()
}

func rewriteSpecialTextPunctuationLine(code string, mode *mathMode, commandState *specialCommandGroupState, target byte, replacement rune, allowLineEndMathSeparator bool) string {
	replace := make(map[int]bool)
	numericListCommas := map[int]bool(nil)
	if target == ',' {
		numericListCommas = specialNumericTextListCommaPositions(code)
	}
	for i := 0; i < len(code); {
		if commandState.pending {
			next, handled := consumePendingSpecialCommandArgument(code[i:], commandState)
			if handled {
				i += next
				if i >= len(code) {
					break
				}
				continue
			}
		}
		if commandState.active() {
			next, ok := consumeSpecialCommandGroup(code, i, commandState)
			i = next
			if !ok {
				break
			}
			commandState.stack = commandState.stack[:0]
			i += consumeSpecialCommandArguments(code[i:], commandState)
			continue
		}
		if *mode != mathNone {
			next, ok := findMathEnd(code[i:], *mode)
			if !ok {
				break
			}
			i += next
			*mode = mathNone
			continue
		}
		if code[i] == '\\' {
			if next, math, openingLen := findMathStart(code[i:]); next == 0 && openingLen > 0 {
				i += openingLen
				*mode = math
				continue
			}
			i += consumeSpecialCommandInvocation(code[i:], commandState)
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
		if code[i] == target && (numericListCommas[i] ||
			shouldRewriteSpecialTextPunctuation(code, i, target, allowLineEndMathSeparator)) {
			replace[i] = true
		}
		_, size := utf8.DecodeRuneInString(code[i:])
		i += size
	}
	if len(replace) == 0 {
		return code
	}
	var out strings.Builder
	for i := 0; i < len(code); {
		if replace[i] {
			out.WriteRune(replacement)
			i++
			continue
		}
		_, size := utf8.DecodeRuneInString(code[i:])
		out.WriteString(code[i : i+size])
		i += size
	}
	return out.String()
}

func shouldRewriteSpecialTextPunctuation(code string, pos int, target byte, allowLineEndMathSeparator bool) bool {
	if specialBarePathAt(code, pos) {
		return false
	}
	if (target == '?' || target == '!') && specialQuestionPlaceholderAt(code, pos) {
		return false
	}
	left := strings.TrimRightFunc(code[:pos], unicode.IsSpace)
	right := strings.TrimLeftFunc(code[pos+1:], unicode.IsSpace)
	if left == "" {
		return false
	}
	leftMath := strings.HasSuffix(left, `\)`)
	leftRune, _ := utf8.DecodeLastRuneInString(left)
	leftChinese := unicode.In(leftRune, unicode.Han) || isCJKPunctuation(leftRune)
	if right == "" {
		return allowLineEndMathSeparator && (leftMath || (!specialDisplayMathTail(left) && (leftChinese || specialTextContextBefore(left) || specialNumericItemLineEndContext(code, pos))))
	}
	rightMath := strings.HasPrefix(right, `\(`)
	rightRune, _ := utf8.DecodeRuneInString(right)
	rightChinese := unicode.In(rightRune, unicode.Han) || isCJKPunctuation(rightRune)
	prev := beforeNonSpace(left)
	next := firstNonSpace(right)
	if leftMath && rightMath {
		return true
	}
	if (leftMath && rightChinese) || (rightMath && leftChinese) || (leftChinese && rightChinese) {
		return true
	}
	if (target == '?' || target == '!') && rightChinese && unicode.IsDigit(leftRune) {
		return true
	}
	if leftChinese && specialASCIIProseAtomRight(code, pos) {
		return true
	}
	if prev == '\\' || next == '\\' {
		if target == ',' && next == '\\' && prev == '}' && specialTextContextBefore(left) && specialTeXMathCommandAtomAfter(right) {
			return true
		}
		return false
	}
	return rightChinese && specialASCIIProseAtomLeft(code, pos)
}

func specialNumericItemLineEndContext(code string, pos int) bool {
	prefix := strings.TrimSpace(code[:pos])
	if !strings.HasPrefix(prefix, `\item`) {
		return false
	}
	body := strings.TrimSpace(strings.TrimPrefix(prefix, `\item`))
	return specialNumericTextListRe.MatchString(body)
}

func specialTextContextBefore(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Han) || isCJKPunctuation(r) {
			return true
		}
	}
	return false
}

func specialDisplayMathTail(s string) bool {
	return strings.HasSuffix(s, `\]`) || strings.HasSuffix(s, `$$`)
}

var specialNumericTextListRe = regexp.MustCompile(`[+-]?(?:\d+(?:\.\d+)?|\.\d+)(?:,[ \t]+[+-]?(?:\d+(?:\.\d+)?|\.\d+)){2,}`)

func specialNumericTextListCommaPositions(code string) map[int]bool {
	positions := make(map[int]bool)
	for _, match := range specialNumericTextListRe.FindAllStringIndex(code, -1) {
		if !specialNumericTextListHasChineseContext(code, match[0], match[1]) ||
			specialNumericTextListHasProtectedFrame(code, match[0], match[1]) {
			continue
		}
		for i := match[0]; i < match[1]; i++ {
			if code[i] == ',' {
				positions[i] = true
			}
		}
	}
	return positions
}

func specialNumericTextListHasChineseContext(code string, start, end int) bool {
	for _, r := range code[:start] + code[end:] {
		if unicode.In(r, unicode.Han) {
			return true
		}
	}
	return false
}

func specialNumericTextListHasProtectedFrame(code string, start, end int) bool {
	left := strings.TrimRightFunc(code[:start], unicode.IsSpace)
	right := strings.TrimLeftFunc(code[end:], unicode.IsSpace)
	if left != "" {
		r, _ := utf8.DecodeLastRuneInString(left)
		if r == ',' || strings.ContainsRune("([{（［｛", r) {
			return true
		}
	}
	if right != "" {
		r, _ := utf8.DecodeRuneInString(right)
		if r == ',' || strings.ContainsRune(")]}）］｝", r) {
			return true
		}
	}
	tokenStart := start
	for tokenStart > 0 {
		r, size := utf8.DecodeLastRuneInString(code[:tokenStart])
		if unicode.IsSpace(r) {
			break
		}
		tokenStart -= size
	}
	prefixToken := strings.ToLower(code[tokenStart:start])
	return strings.Contains(prefixToken, "/") || strings.Contains(prefixToken, `\jobname`)
}

func specialInlineFormulaTailAt(code string, pos int) bool {
	left := strings.TrimRightFunc(code[:pos], unicode.IsSpace)
	return strings.HasSuffix(left, `\)`)
}

func specialASCIIProseAtomLeft(code string, pos int) bool {
	left := strings.TrimRightFunc(code[:pos], unicode.IsSpace)
	if left == "" {
		return false
	}
	end := len(left)
	start := end
	for start > 0 {
		r, size := utf8.DecodeLastRuneInString(left[:start])
		if !isASCIIAlphaRune(r) {
			break
		}
		start -= size
	}
	if start == end {
		return false
	}
	return specialASCIIProseBoundaryBefore(left, start)
}

func specialASCIIProseAtomRight(code string, pos int) bool {
	right := strings.TrimLeftFunc(code[pos+1:], unicode.IsSpace)
	if right == "" {
		return false
	}
	end := 0
	for end < len(right) {
		r, size := utf8.DecodeRuneInString(right[end:])
		if !isASCIIAlphaRune(r) {
			break
		}
		end += size
	}
	if end == 0 {
		return false
	}
	return specialASCIIProseBoundaryAfter(right, end)
}

func isASCIIAlphaRune(r rune) bool {
	return (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z')
}

func specialASCIIProseBoundaryBefore(s string, pos int) bool {
	if pos == 0 {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(s[:pos])
	return unicode.IsSpace(r) || unicode.In(r, unicode.Han) || isCJKPunctuation(r)
}

func specialASCIIProseBoundaryAfter(s string, pos int) bool {
	if pos == len(s) {
		return true
	}
	r, _ := utf8.DecodeRuneInString(s[pos:])
	return unicode.IsSpace(r) || unicode.In(r, unicode.Han) || isCJKPunctuation(r)
}

func specialBarePathAt(code string, pos int) bool {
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
	if strings.Contains(token, `\jobname`) || specialSlashPathToken(token) {
		return true
	}
	for _, extension := range []string{".tex", ".png", ".jpg", ".jpeg", ".pdf", ".svg", ".eps"} {
		if strings.Contains(token, extension) {
			return true
		}
	}
	return false
}

func specialSlashPathToken(token string) bool {
	if !strings.Contains(token, "/") {
		return false
	}
	for _, marker := range []string{"img/", "http://", "https://", "www."} {
		if strings.Contains(token, marker) {
			return true
		}
	}
	parts := strings.Split(token, "/")
	for _, part := range parts {
		if containsHan(part) {
			return false
		}
	}
	return true
}

type specialCommandGroupState struct {
	stack        []byte
	pending      bool
	allowPending bool
}

func (s *specialCommandGroupState) active() bool {
	return len(s.stack) > 0
}

func specialCommandAllowsPending(name string) bool {
	switch name {
	case "item", "clearpage", "newpage", "centering", "smallskip", "medskip", "bigskip", "noindent", "linebreak", "break", "hfill", "vfill", "par":
		return false
	default:
		return true
	}
}

func consumePendingSpecialCommandArgument(code string, state *specialCommandGroupState) (int, bool) {
	if !state.pending {
		return 0, false
	}
	start := 0
	for start < len(code) && (code[start] == ' ' || code[start] == '\t') {
		start++
	}
	if start == len(code) {
		return len(code), true
	}
	if code[start] != '[' && code[start] != '{' {
		state.pending = false
		state.allowPending = false
		return 0, false
	}
	state.pending = false
	next := start + consumeSpecialCommandArguments(code[start:], state)
	state.allowPending = false
	return next, true
}

func specialCommandGroupClose(open byte) byte {
	if open == '[' {
		return ']'
	}
	return '}'
}

// consumeSpecialCommandGroup scans a command argument, preserving nested
// groups and carrying an unfinished group across source lines.
func consumeSpecialCommandGroup(code string, start int, state *specialCommandGroupState) (int, bool) {
	for i := start; i < len(code); {
		if code[i] == '%' && !isEscaped(code, i) {
			return len(code), false
		}
		if code[i] == '\\' {
			size := texCommandSize(code[i:])
			if size > 0 {
				i += size
				continue
			}
		}
		switch code[i] {
		case '{':
			state.stack = append(state.stack, specialCommandGroupClose(code[i]))
		case '[':
			// Square brackets inside a brace argument are ordinary math/text
			// characters (for example \left[...\right)); only track nested
			// brackets while already inside an optional [] argument.
			if len(state.stack) > 0 && state.stack[len(state.stack)-1] == ']' {
				state.stack = append(state.stack, ']')
			}
		case '}', ']':
			if len(state.stack) > 0 && code[i] == state.stack[len(state.stack)-1] {
				state.stack = state.stack[:len(state.stack)-1]
				if len(state.stack) == 0 {
					return i + 1, true
				}
			}
		}
		i++
	}
	return len(code), false
}

// consumeSpecialCommandArguments consumes optional and required command
// arguments. If an argument spans lines, state.stack remains active so the
// caller can protect continuation lines until the matching close delimiter.
func consumeSpecialCommandArguments(code string, state *specialCommandGroupState) int {
	for i := 0; i < len(code); {
		groupStart := i
		for groupStart < len(code) && (code[groupStart] == ' ' || code[groupStart] == '\t') {
			groupStart++
		}
		if groupStart >= len(code) {
			return groupStart
		}
		if code[groupStart] != '[' && code[groupStart] != '{' {
			return groupStart
		}
		state.stack = append(state.stack, specialCommandGroupClose(code[groupStart]))
		next, ok := consumeSpecialCommandGroup(code, groupStart+1, state)
		if !ok {
			return len(code)
		}
		state.stack = state.stack[:0]
		i = next
	}
	return len(code)
}

func consumeSpecialCommandInvocation(code string, state *specialCommandGroupState) int {
	end := texCommandSize(code)
	if end <= 0 {
		return 1
	}
	if end == len(`\verb`) && strings.HasPrefix(code, `\verb`) {
		return skipSpecialCommandInvocation(code)
	}
	commandName := strings.TrimPrefix(code[:end], `\`)
	state.allowPending = specialCommandAllowsPending(commandName)
	state.pending = false
	if end < len(code) && code[end] == '*' {
		end++
	}
	consumed := consumeSpecialCommandArguments(code[end:], state)
	next := end + consumed
	if !state.active() && state.allowPending && strings.TrimSpace(code[next:]) == "" {
		state.pending = true
	}
	return next
}

func skipSpecialCommandInvocation(s string) int {
	end := texCommandSize(s)
	if end <= 0 {
		return 1
	}
	if end == len(`\verb`) && strings.HasPrefix(s, `\verb`) {
		verbEnd := end
		if verbEnd < len(s) && s[verbEnd] == '*' {
			verbEnd++
		}
		if verbEnd >= len(s) || unicode.IsSpace(rune(s[verbEnd])) {
			return len(s)
		}
		delimiter := s[verbEnd]
		if closePos := strings.IndexByte(s[verbEnd+1:], delimiter); closePos >= 0 {
			return verbEnd + 1 + closePos + 1
		}
		return len(s)
	}
	for end < len(s) {
		groupStart := end
		for groupStart < len(s) && (s[groupStart] == ' ' || s[groupStart] == '\t') {
			groupStart++
		}
		if groupStart >= len(s) {
			return end
		}
		switch s[groupStart] {
		case '[', '{':
			next, ok := skipSpecialBalancedGroup(s, groupStart)
			if !ok {
				return len(s)
			}
			end = next
		default:
			return end
		}
	}
	return end
}

func skipSpecialBalancedGroup(s string, start int) (int, bool) {
	if start >= len(s) || (s[start] != '[' && s[start] != '{') {
		return start, false
	}
	open := s[start]
	close := byte('}')
	if open == '[' {
		close = ']'
	}
	depth := 1
	for i := start + 1; i < len(s); i++ {
		if s[i] == '%' && !isEscaped(s, i) {
			return i, false
		}
		if s[i] == '\\' {
			size := texCommandSize(s[i:])
			if size > 0 {
				i += size - 1
			}
			continue
		}
		switch s[i] {
		case open:
			depth++
		case close:
			depth--
			if depth == 0 {
				return i + 1, true
			}
		}
	}
	return len(s), false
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

// rewriteStandaloneConnectorParagraphs removes the paragraph break before a
// short connective that immediately introduces a display or list.  A blank
// paragraph leaves words such as “则” or “因此” as a physical singleton line;
// joining it to the preceding prose paragraph preserves the source wording
// while giving TeX a normal line-breaking opportunity.  The rewrite is kept
// deterministic and conservative: only exact connector lines and known block
// starters are touched.
func rewriteStandaloneConnectorParagraphs(input string) string {
	rewritten, _ := rewriteStandaloneConnectorParagraphsWithChanges("", input)
	return rewritten
}

func rewriteStandaloneConnectorParagraphsWithChanges(path, input string) (string, []rewriteChange) {
	lines := strings.SplitAfter(input, "\n")
	var out []string
	var changes []rewriteChange
	for i, lineWithNL := range lines {
		line, suffix := splitRewriteLineEnding(lineWithNL)
		trimmed := strings.TrimSpace(line)
		if isStandaloneConnector(trimmed) && nextNonBlankStartsDisplayOrList(lines, i+1) {
			blankEnd := len(out)
			for blankEnd > 0 && isBlankLine(out[blankEnd-1]) {
				blankEnd--
			}
			if blankEnd < len(out) && blankEnd > 0 && !connectorJoinBoundary(out[blankEnd-1]) {
				before := strings.Join(out[blankEnd:], "") + line + suffix
				out = out[:blankEnd]
				changes = append(changes, rewriteChange{
					kind:   "standalone_connector_paragraph",
					path:   path,
					line:   i + 1,
					before: before,
					after:  line + suffix,
				})
			}
		}
		out = append(out, line+suffix)
	}
	if len(changes) == 0 {
		return input, nil
	}
	return strings.Join(out, ""), changes
}

func isStandaloneConnector(trimmed string) bool {
	switch trimmed {
	case "即", "故", "则", "而", "因此", "所以", "又", "从而", "于是", "且", "并且", "可得", "得",
		"若", "记", "由", "因为", "因而", "设", "此时", "均有", "联立", "解", "解得", "整理得", "作差得", "又由", "于是有":
		return true
	default:
		return false
	}
}

func nextNonBlankStartsDisplayOrList(lines []string, start int) bool {
	for i := start; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, `\[`) || strings.HasPrefix(trimmed, `\begin{equation`) ||
			strings.HasPrefix(trimmed, `\begin{align`) || strings.HasPrefix(trimmed, `\begin{gather`) ||
			strings.HasPrefix(trimmed, `\begin{multline`) || strings.HasPrefix(trimmed, `\begin{enumerate`) ||
			strings.HasPrefix(trimmed, `\begin{itemize`) || strings.HasPrefix(trimmed, `\begin{circlelist`) {
			return true
		}
		if strings.HasPrefix(trimmed, `\choices`) {
			return true
		}
		return false
	}
	return false
}

func connectorJoinBoundary(previous string) bool {
	trimmed := strings.TrimSpace(previous)
	if strings.HasPrefix(trimmed, "%") || strings.HasPrefix(trimmed, `\chapter`) || strings.HasPrefix(trimmed, `\section`) {
		return true
	}
	for _, prefix := range []string{
		`\begin{problem}`, `\problem`, `\end{problem}`,
		`\begin{answer}`, `\answer{`, `\end{answer}`,
		`\begin{solution}`, `\solution{`, `\end{solution}`,
	} {
		if strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}
	return false
}

var displayOrphanEnvironments = []string{
	"equation", "equation*", "align", "align*", "gather", "gather*", "multline", "multline*",
}

func rewriteDisplayOrphanFix(path, input string) (string, []rewriteChange) {
	rewritten, punctuationChanges := rewriteDisplayPunctuation(path, input)
	rewritten, inlineChanges := rewriteInlineMathPunctuationSpacing(path, rewritten)
	return rewritten, append(punctuationChanges, inlineChanges...)
}

func rewriteDisplayPunctuation(path, input string) (string, []rewriteChange) {
	lines := strings.SplitAfter(input, "\n")
	var changes []rewriteChange
	for i := 0; i < len(lines); i++ {
		line, _ := splitRewriteLineEnding(lines[i])
		if updated, ok := removeMultilineCustomDisplayPunctuation(lines, i); ok {
			changes = append(changes, rewriteChange{kind: "display_punctuation_delete", path: path, line: i + 1, before: line, after: updated})
			continue
		}
		if updated, ok := removeInlineDisplayPunctuation(lines, i); ok {
			changes = append(changes, rewriteChange{kind: "display_punctuation_delete", path: path, line: i + 1, before: line, after: updated})
			continue
		}
		punctuation := strings.TrimSpace(line)
		if !isDisplayOrphanPunctuation(punctuation) {
			continue
		}
		previous := nextNonBlankLineIndexReverse(lines, i-1)
		if previous < 0 || !isDisplayClosureLine(lines, previous) {
			continue
		}
		lines[i] = ""
		changes = append(changes, rewriteChange{
			kind:   "display_punctuation_delete",
			path:   path,
			line:   i + 1,
			before: line,
			after:  "",
		})
	}
	if len(changes) == 0 {
		return input, nil
	}
	return strings.Join(lines, ""), changes
}

func removeMultilineCustomDisplayPunctuation(lines []string, index int) (string, bool) {
	line, suffix := splitRewriteLineEnding(lines[index])
	for _, command := range examDisplayCommands {
		for start := index; start >= 0; start-- {
			candidate, _ := splitRewriteLineEnding(lines[start])
			if !strings.HasPrefix(strings.TrimSpace(candidate), command) {
				continue
			}
			_, endLine, endPos, ok := customDisplayArgumentSpan(lines, start, command)
			if !ok || endLine != index {
				break
			}
			if _, punctuationPos, ok := trailingDisplayPunctuation(line[endPos+1:]); ok {
				tail := line[endPos+1:]
				lines[index] = line[:endPos+1] + tail[:punctuationPos] + tail[punctuationPos+len(strings.TrimSpace(tail)):] + suffix
				return strings.TrimSuffix(lines[index], suffix), true
			}
		}
	}
	return "", false
}

func isDisplayClosureLine(lines []string, index int) bool {
	line, _ := splitRewriteLineEnding(lines[index])
	trimmed := strings.TrimSpace(line)
	if strings.HasSuffix(trimmed, `\]`) {
		return true
	}
	for _, env := range displayOrphanEnvironments {
		if strings.HasSuffix(trimmed, `\end{`+env+`}`) {
			return true
		}
	}
	for _, command := range examDisplayCommands {
		if !strings.HasPrefix(trimmed, command) {
			continue
		}
		_, endLine, endPos, ok := customDisplayArgumentSpan(lines, index, command)
		if ok && endLine == index && strings.TrimSpace(line[endPos+1:]) == "" {
			return true
		}
	}
	return false
}

func removeInlineDisplayPunctuation(lines []string, index int) (string, bool) {
	line, suffix := splitRewriteLineEnding(lines[index])
	for _, token := range []string{`\]`} {
		if pos := strings.LastIndex(line, token); pos >= 0 {
			if _, punctuationPos, ok := trailingDisplayPunctuation(line[pos+len(token):]); ok {
				tail := line[pos+len(token):]
				lines[index] = line[:pos+len(token)] + tail[:punctuationPos] + tail[punctuationPos+len(strings.TrimSpace(tail)):] + suffix
				return strings.TrimSuffix(lines[index], suffix), true
			}
		}
	}
	for _, env := range displayOrphanEnvironments {
		token := `\end{` + env + `}`
		if pos := strings.LastIndex(line, token); pos >= 0 {
			if _, punctuationPos, ok := trailingDisplayPunctuation(line[pos+len(token):]); ok {
				tail := line[pos+len(token):]
				lines[index] = line[:pos+len(token)] + tail[:punctuationPos] + tail[punctuationPos+len(strings.TrimSpace(tail)):] + suffix
				return strings.TrimSuffix(lines[index], suffix), true
			}
		}
	}
	for _, command := range examDisplayCommands {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, command) {
			continue
		}
		_, endLine, endPos, ok := customDisplayArgumentSpan(lines, index, command)
		if !ok || endLine != index {
			continue
		}
		if _, punctuationPos, ok := trailingDisplayPunctuation(line[endPos+1:]); ok {
			tail := line[endPos+1:]
			lines[index] = line[:endPos+1] + tail[:punctuationPos] + tail[punctuationPos+len(strings.TrimSpace(tail)):] + suffix
			return strings.TrimSuffix(lines[index], suffix), true
		}
	}
	return "", false
}

func rewriteInlineMathPunctuationSpacing(path, input string) (string, []rewriteChange) {
	lines := strings.SplitAfter(input, "\n")
	var changes []rewriteChange
	for i, raw := range lines {
		line, suffix := splitRewriteLineEnding(raw)
		comment := len(line)
		if p := strings.Index(line, "%"); p >= 0 && !isEscaped(line, p) {
			comment = p
		}
		prefix := line[:comment]
		beforeTerminal := prefix
		for close := strings.Index(prefix, `\)`); close >= 0; {
			j := close
			for j > 0 && (prefix[j-1] == ' ' || prefix[j-1] == '\t') {
				j--
			}
			r, size := utf8.DecodeLastRuneInString(prefix[:j])
			commaStart := j - size
			if (r == ',' || r == '，') && (commaStart == 0 || prefix[commaStart-1] != '\\') {
				rest := strings.TrimLeft(prefix[close+2:], " \t")
				prefix = prefix[:commaStart] + prefix[close:close+2] + "，" + rest
			}
			next := close + 2
			if next >= len(prefix) {
				break
			}
			rel := strings.Index(prefix[next:], `\)`)
			if rel < 0 {
				break
			}
			close = next + rel
		}
		terminalChanged := prefix != beforeTerminal
		var b strings.Builder
		pos := 0
		changed := false
		for {
			rel := strings.Index(prefix[pos:], `\)`)
			if rel < 0 {
				b.WriteString(prefix[pos:])
				break
			}
			close := pos + rel
			b.WriteString(prefix[pos : close+2])
			n := close + 2
			for n < len(prefix) && (prefix[n] == ' ' || prefix[n] == '\t') {
				n++
			}
			r, size := utf8.DecodeRuneInString(prefix[n:])
			if n < len(prefix) && strings.ContainsRune(".,。；：？！，", r) {
				if n > close+2 {
					changed = true
				}
				b.WriteString(prefix[n : n+size])
				pos = n + size
			} else {
				pos = close + 2
			}
		}
		if changed || terminalChanged {
			before := line
			line = b.String() + line[comment:]
			lines[i] = line + suffix
			kind := "inline_punctuation_bind"
			if terminalChanged {
				kind = "inline_terminal_comma_move"
			}
			changes = append(changes, rewriteChange{kind: kind, path: path, line: i + 1, before: before, after: line})
		}
	}
	if len(changes) == 0 {
		return input, nil
	}
	return strings.Join(lines, ""), changes
}

func trailingDisplayPunctuation(s string) (punctuation string, offset int, ok bool) {
	trimmed := strings.TrimSpace(s)
	if !isDisplayOrphanPunctuation(trimmed) {
		return "", 0, false
	}
	leading := len(s) - len(strings.TrimLeftFunc(s, unicode.IsSpace))
	return trimmed, leading, true
}

func nextNonBlankLineIndexReverse(lines []string, start int) int {
	for i := start; i >= 0; i-- {
		line, _ := splitRewriteLineEnding(lines[i])
		if strings.TrimSpace(line) != "" {
			return i
		}
	}
	return -1
}

func isDisplayOrphanPunctuation(line string) bool {
	switch line {
	case ".", "。", "；", "：", "？", "！":
		return true
	default:
		return false
	}
}

func customDisplayArgumentSpan(lines []string, start int, command string) (openPos, endLine, endPos int, ok bool) {
	line, _ := splitRewriteLineEnding(lines[start])
	trimmed := strings.TrimSpace(line)
	commandPos := strings.Index(line, command)
	if commandPos < 0 || !strings.HasPrefix(trimmed, command) {
		return 0, 0, 0, false
	}
	pos := commandPos + len(command)
	for pos < len(line) && (line[pos] == ' ' || line[pos] == '\t') {
		pos++
	}
	if pos < len(line) && line[pos] == '[' {
		depth := 1
		pos++
		for pos < len(line) && depth > 0 {
			if line[pos] == '[' && !isEscaped(line, pos) {
				depth++
			} else if line[pos] == ']' && !isEscaped(line, pos) {
				depth--
			}
			pos++
		}
		if depth != 0 {
			return 0, 0, 0, false
		}
	}
	for pos < len(line) && (line[pos] == ' ' || line[pos] == '\t') {
		pos++
	}
	if pos >= len(line) || line[pos] != '{' {
		return 0, 0, 0, false
	}
	openPos = pos
	depth := 0
	for current := start; current < len(lines); current++ {
		currentLine, _ := splitRewriteLineEnding(lines[current])
		begin := 0
		if current == start {
			begin = openPos
		}
		for p := begin; p < len(currentLine); p++ {
			if currentLine[p] == '%' && !isEscaped(currentLine, p) {
				break
			}
			if currentLine[p] == '{' && !isEscaped(currentLine, p) {
				depth++
			} else if currentLine[p] == '}' && !isEscaped(currentLine, p) {
				depth--
				if depth == 0 {
					return openPos, current, p, true
				}
			}
		}
	}
	return 0, 0, 0, false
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
	if !strings.HasSuffix(segment, `\)`) {
		return segment
	}
	body := strings.TrimSuffix(segment, `\)`)
	var out strings.Builder
	for start := 0; start < len(body); {
		pos := -1
		token := ""
		for _, candidate := range []string{`\lim\limits_`, `\lim_`} {
			candidatePos := strings.Index(body[start:], candidate)
			if candidatePos >= 0 && (pos < 0 || candidatePos < pos) {
				pos = candidatePos
				token = candidate
			}
		}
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
		out.WriteString(token)
		start = pos + len(token)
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
	return isChinesePunctuationContext(prev, next) || containsHan(lastRunes(prior, 10)) || containsHan(firstRunes(after, 10))
}

func specialQuestionPlaceholderAt(code string, pos int) bool {
	left := strings.TrimRightFunc(code[:pos], unicode.IsSpace)
	right := strings.TrimLeftFunc(code[pos+1:], unicode.IsSpace)
	return strings.HasSuffix(left, "“") && strings.HasPrefix(right, "”")
}

func specialTeXMathCommandAtomAfter(s string) bool {
	if len(s) < 2 || s[0] != '\\' || !isASCIIAlphaRune(rune(s[1])) {
		return false
	}
	i := 1
	for i < len(s) && isASCIIAlphaRune(rune(s[i])) {
		i++
	}
	return i < len(s) && (s[i] == '{' || s[i] == ' ' || s[i] == '\t' || s[i] == ',')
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
	if preservedSpecialSectionRe.MatchString(trimmed) {
		return false
	}
	switch {
	case strings.HasPrefix(trimmed, `\additionalproblemsection`),
		strings.HasPrefix(trimmed, `\referenceproblemsection`),
		strings.HasPrefix(trimmed, `\optionalproblemsection`):
		return true
	case (strings.HasPrefix(trimmed, `\section{`) ||
		strings.HasPrefix(trimmed, `\section*{`) ||
		strings.HasPrefix(trimmed, `\subsection{`) ||
		strings.HasPrefix(trimmed, `\subsection*{`)) &&
		containsExamOrganizationSectionName(trimmed):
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

var preservedSpecialSectionRe = regexp.MustCompile(`^\\section\{(?:附加题|选做题|选作题|选考题|选答题|参考题)(?:[：:](?:选择题|填空题|解答题|单选题|多选题))?\}$`)

func containsExamOrganizationSectionName(line string) bool {
	for _, name := range []string{"必考题", "附加题", "选做题", "选作题", "选考题", "选答题", "参考题"} {
		if strings.Contains(line, name) {
			return true
		}
	}
	return false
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
