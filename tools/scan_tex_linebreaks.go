package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type linebreakHit struct {
	Category string `json:"category"`
	Path     string `json:"path"`
	Line     int    `json:"line"`
	Text     string `json:"text"`
}

type textRange struct {
	start int
	end   int
}

func main() {
	root := flag.String("root", "content", "TeX content root or a single TeX file")
	write := flag.Bool("write", false, "rewrite low-risk shortstack linebreaks")
	jsonl := flag.Bool("jsonl", false, "print machine-readable JSONL hits")
	maxPrint := flag.Int("max", 120, "maximum hits to print")
	flag.Parse()

	files, err := collectLinebreakTexFiles(*root)
	if err != nil {
		exitLinebreakErr(err)
	}

	var allHits []linebreakHit
	changedFiles := 0
	backupRoot := ""
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			exitLinebreakErr(err)
		}
		input := string(data)
		hits := scanLinebreaks(file, input)
		allHits = append(allHits, hits...)
		if !*write {
			continue
		}
		rewritten, changed := rewriteShortstackLinebreaks(input)
		if changed {
			if backupRoot == "" {
				backupRoot = filepath.Join("content_backup", time.Now().Format("20060102_150405")+"_linebreaks")
			}
			if err := backupLinebreakOriginal(file, data, backupRoot); err != nil {
				exitLinebreakErr(err)
			}
			if err := os.WriteFile(file, []byte(rewritten), 0644); err != nil {
				exitLinebreakErr(err)
			}
			changedFiles++
		}
	}

	if *jsonl {
		for _, hit := range allHits {
			data, err := json.Marshal(hit)
			if err != nil {
				exitLinebreakErr(err)
			}
			fmt.Println(string(data))
		}
		return
	}

	fmt.Printf("scanned_files=%d\n", len(files))
	fmt.Printf("hits=%d\n", len(allHits))
	if *write {
		fmt.Printf("changed_files=%d\n", changedFiles)
		if backupRoot != "" {
			fmt.Printf("backup_root=%s\n", backupRoot)
		}
	}
	for i, hit := range allHits {
		if i >= *maxPrint {
			fmt.Printf("... %d more\n", len(allHits)-i)
			break
		}
		fmt.Printf("%s:%d [%s] %s\n", hit.Path, hit.Line, hit.Category, hit.Text)
	}
}

func backupLinebreakOriginal(path string, data []byte, backupRoot string) error {
	backupPath := filepath.Join(backupRoot, path)
	if err := os.MkdirAll(filepath.Dir(backupPath), 0755); err != nil {
		return err
	}
	return os.WriteFile(backupPath, data, 0644)
}

func collectLinebreakTexFiles(root string) ([]string, error) {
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

func scanLinebreaks(path string, input string) []linebreakHit {
	shortstacks := findShortstackRanges(input)
	var hits []linebreakHit
	for _, r := range shortstacks {
		text := input[r.start:r.end]
		if strings.Contains(text, `\\`) {
			hits = append(hits, linebreakHit{
				Category: "shortstack_linebreak",
				Path:     path,
				Line:     lineNumberAtLinebreak(input, r.start),
				Text:     compactLinebreakText(text),
			})
		}
	}

	var envStack []string
	for i := 0; i < len(input); {
		if input[i] == '%' && !linebreakEscaped(input, i) {
			if next := strings.IndexByte(input[i:], '\n'); next >= 0 {
				i += next + 1
				continue
			}
			break
		}
		if begin, name, ok := readBeginOrEndEnv(input, i, true); ok {
			envStack = append(envStack, name)
			i = begin
			continue
		}
		if end, name, ok := readBeginOrEndEnv(input, i, false); ok {
			envStack = popEnv(envStack, name)
			i = end
			continue
		}
		if strings.HasPrefix(input[i:], `\\`) {
			if !insideAnyRange(shortstacks, i) && !linebreakAllowedEnv(topEnv(envStack)) {
				hits = append(hits, linebreakHit{
					Category: "manual_linebreak",
					Path:     path,
					Line:     lineNumberAtLinebreak(input, i),
					Text:     compactLinebreakText(lineAtLinebreak(input, i)),
				})
			}
			i += 2
			continue
		}
		_, size := utf8.DecodeRuneInString(input[i:])
		if size <= 0 {
			size = 1
		}
		i += size
	}
	return hits
}

func rewriteShortstackLinebreaks(input string) (string, bool) {
	var out strings.Builder
	changed := false
	for i := 0; i < len(input); {
		parsed, ok := parseShortstack(input, i)
		if !ok {
			r, size := utf8.DecodeRuneInString(input[i:])
			out.WriteRune(r)
			i += size
			continue
		}
		content := input[parsed.start:parsed.end]
		rewritten := replaceShortstackBreaks(content)
		if content != rewritten {
			changed = true
		}
		out.WriteString(rewritten)
		i = parsed.endWithCommand
	}
	return out.String(), changed
}

func findShortstackRanges(input string) []textRange {
	var ranges []textRange
	for i := 0; i < len(input); {
		parsed, ok := parseShortstack(input, i)
		if ok {
			ranges = append(ranges, textRange{start: parsed.start, end: parsed.end})
			i = parsed.endWithCommand
			continue
		}
		_, size := utf8.DecodeRuneInString(input[i:])
		if size <= 0 {
			size = 1
		}
		i += size
	}
	return ranges
}

type shortstackParse struct {
	start          int
	end            int
	endWithCommand int
}

func parseShortstack(input string, pos int) (shortstackParse, bool) {
	const command = `\shortstack`
	if !strings.HasPrefix(input[pos:], command) || linebreakEscaped(input, pos) {
		return shortstackParse{}, false
	}
	i := pos + len(command)
	i = skipLinebreakSpaces(input, i)
	if i < len(input) && input[i] == '[' {
		end := findClosingBracket(input, i, '[', ']')
		if end < 0 {
			return shortstackParse{}, false
		}
		i = skipLinebreakSpaces(input, end+1)
	}
	if i >= len(input) || input[i] != '{' {
		return shortstackParse{}, false
	}
	end := findClosingBracket(input, i, '{', '}')
	if end < 0 {
		return shortstackParse{}, false
	}
	return shortstackParse{start: i + 1, end: end, endWithCommand: end + 1}, true
}

func replaceShortstackBreaks(content string) string {
	var out strings.Builder
	for i := 0; i < len(content); {
		if strings.HasPrefix(content[i:], `\\`) {
			i += 2
			if i < len(content) && content[i] == '[' {
				if end := findClosingBracket(content, i, '[', ']'); end >= 0 {
					i = end + 1
				}
			}
			for i < len(content) {
				r, size := utf8.DecodeRuneInString(content[i:])
				if !unicode.IsSpace(r) {
					break
				}
				i += size
			}
			appendLinebreakJoin(&out, content[i:])
			continue
		}
		r, size := utf8.DecodeRuneInString(content[i:])
		out.WriteRune(r)
		i += size
	}
	return strings.Join(strings.Fields(out.String()), " ")
}

func appendLinebreakJoin(out *strings.Builder, after string) {
	prev := lastNonSpaceRune(out.String())
	next := firstNonSpaceRuneIn(after)
	if prev == 0 || next == 0 {
		return
	}
	if isHanLinebreakJoin(prev, next) || isCJKPunctuationLinebreak(prev) || isCJKPunctuationLinebreak(next) {
		return
	}
	if !strings.HasSuffix(out.String(), " ") {
		out.WriteByte(' ')
	}
}

func lastNonSpaceRune(s string) rune {
	for len(s) > 0 {
		r, size := utf8.DecodeLastRuneInString(s)
		if !unicode.IsSpace(r) {
			return r
		}
		s = s[:len(s)-size]
	}
	return 0
}

func firstNonSpaceRuneIn(s string) rune {
	for _, r := range s {
		if !unicode.IsSpace(r) {
			return r
		}
	}
	return 0
}

func isHanLinebreakJoin(a rune, b rune) bool {
	return unicode.In(a, unicode.Han) && unicode.In(b, unicode.Han)
}

func isCJKPunctuationLinebreak(r rune) bool {
	switch r {
	case '，', '。', '；', '：', '、', '？', '！', '（', '）', '《', '》', '“', '”':
		return true
	default:
		return false
	}
}

func readBeginOrEndEnv(input string, pos int, begin bool) (int, string, bool) {
	prefix := `\end{`
	if begin {
		prefix = `\begin{`
	}
	if !strings.HasPrefix(input[pos:], prefix) || linebreakEscaped(input, pos) {
		return pos, "", false
	}
	start := pos + len(prefix)
	end := strings.IndexByte(input[start:], '}')
	if end < 0 {
		return pos, "", false
	}
	name := input[start : start+end]
	return start + end + 1, name, true
}

func linebreakAllowedEnv(env string) bool {
	switch env {
	case "tabular", "tabular*", "array", "cases", "aligned", "alignedat", "align", "align*", "split", "gathered",
		"matrix", "pmatrix", "bmatrix", "Bmatrix", "vmatrix", "Vmatrix", "smallmatrix":
		return true
	default:
		return false
	}
}

func topEnv(stack []string) string {
	if len(stack) == 0 {
		return ""
	}
	return stack[len(stack)-1]
}

func popEnv(stack []string, name string) []string {
	for i := len(stack) - 1; i >= 0; i-- {
		if stack[i] == name {
			return stack[:i]
		}
	}
	return stack
}

func insideAnyRange(ranges []textRange, pos int) bool {
	for _, r := range ranges {
		if pos >= r.start && pos < r.end {
			return true
		}
		if pos < r.start {
			return false
		}
	}
	return false
}

func findClosingBracket(s string, openPos int, open byte, close byte) int {
	depth := 0
	for i := openPos; i < len(s); i++ {
		if s[i] == '%' && !linebreakEscaped(s, i) {
			if next := strings.IndexByte(s[i:], '\n'); next >= 0 {
				i += next
				continue
			}
			return -1
		}
		if s[i] == open && !linebreakEscaped(s, i) {
			depth++
			continue
		}
		if s[i] == close && !linebreakEscaped(s, i) {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func skipLinebreakSpaces(s string, pos int) int {
	for pos < len(s) {
		r, size := utf8.DecodeRuneInString(s[pos:])
		if !unicode.IsSpace(r) {
			break
		}
		pos += size
	}
	return pos
}

func linebreakEscaped(s string, pos int) bool {
	backslashes := 0
	for i := pos - 1; i >= 0 && s[i] == '\\'; i-- {
		backslashes++
	}
	return backslashes%2 == 1
}

func lineNumberAtLinebreak(s string, pos int) int {
	return strings.Count(s[:pos], "\n") + 1
}

func lineAtLinebreak(s string, pos int) string {
	start := strings.LastIndexByte(s[:pos], '\n') + 1
	endRel := strings.IndexByte(s[pos:], '\n')
	if endRel < 0 {
		return s[start:]
	}
	return s[start : pos+endRel]
}

func compactLinebreakText(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func exitLinebreakErr(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
