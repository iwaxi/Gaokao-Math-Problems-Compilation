package main

import (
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

type envChange struct {
	kind string
	path string
	line int
	text string
}

func main() {
	root := flag.String("root", "content", "content root or a single TeX file")
	write := flag.Bool("write", false, "write changes to files")
	maxPrint := flag.Int("max", 120, "maximum changes to print")
	flag.Parse()

	files, err := collectEnvFiles(*root)
	if err != nil {
		exitEnvErr(err)
	}

	backupRoot := ""
	var changes []envChange
	var changedFiles []string
	for _, file := range files {
		originalBytes, err := os.ReadFile(file)
		if err != nil {
			exitEnvErr(err)
		}
		original := string(originalBytes)
		rewritten, fileChanges := migrateEnvFile(file, original)
		if len(fileChanges) == 0 {
			continue
		}
		changes = append(changes, fileChanges...)
		changedFiles = append(changedFiles, file)
		if !*write {
			continue
		}
		if backupRoot == "" {
			backupRoot = filepath.Join("content_backup", time.Now().Format("20060102_150405")+"_tex_env_migration")
		}
		if err := backupEnvOriginal(file, originalBytes, backupRoot); err != nil {
			exitEnvErr(err)
		}
		if err := os.WriteFile(file, []byte(rewritten), 0644); err != nil {
			exitEnvErr(err)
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
		fmt.Printf("%s:%d [%s] %s\n", change.path, change.line, change.kind, truncateEnv(change.text, 220))
	}
}

func collectEnvFiles(root string) ([]string, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		if filepath.Ext(root) != ".tex" {
			return nil, fmt.Errorf("%s is not a .tex file", root)
		}
		return []string{root}, nil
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

func migrateEnvFile(path string, input string) (string, []envChange) {
	rewritten, macroChanges := migrateAnswerSolutionCommands(path, input)
	rewritten, problemChanges := migrateProblemCommands(path, rewritten)
	return rewritten, append(macroChanges, problemChanges...)
}

func migrateAnswerSolutionCommands(path string, input string) (string, []envChange) {
	var out strings.Builder
	var changes []envChange
	for i := 0; i < len(input); {
		name, commandLen, ok := readAnswerSolutionCommand(input[i:])
		if !ok || isInEnvLineComment(input, i) {
			out.WriteByte(input[i])
			i++
			continue
		}
		argStart := skipHorizontalSpace(input, i+commandLen)
		if argStart >= len(input) || input[argStart] != '{' {
			out.WriteString(input[i : i+commandLen])
			i += commandLen
			continue
		}
		argEnd, ok := findBalancedBraceEnd(input, argStart)
		if !ok {
			out.WriteString(input[i : i+commandLen])
			i += commandLen
			continue
		}
		body := normalizeEnvBody(input[argStart+1 : argEnd])
		out.WriteString(`\begin{` + name + `}`)
		out.WriteString("\n")
		out.WriteString(body)
		out.WriteString("\n")
		out.WriteString(`\end{` + name + `}`)
		changes = append(changes, envChange{
			kind: "command_to_env_" + name,
			path: path,
			line: lineNumberAt(input, i),
			text: "\\" + name,
		})
		i = argEnd + 1
	}
	return out.String(), changes
}

func readAnswerSolutionCommand(s string) (string, int, bool) {
	for _, name := range []string{"answer", "solution"} {
		command := `\` + name
		if strings.HasPrefix(s, command) && commandBoundary(s, len(command)) {
			return name, len(command), true
		}
	}
	return "", 0, false
}

func migrateProblemCommands(path string, input string) (string, []envChange) {
	var out strings.Builder
	var changes []envChange
	inProblem := false
	for i := 0; i < len(input); {
		if isInEnvLineComment(input, i) {
			out.WriteByte(input[i])
			i++
			continue
		}
		switch {
		case strings.HasPrefix(input[i:], `\begin{problem}`):
			if inProblem {
				appendProblemEnd(&out)
				changes = append(changes, envChange{kind: "insert_end_problem", path: path, line: lineNumberAt(input, i), text: `\begin{problem}`})
			}
			out.WriteString(`\begin{problem}`)
			i += len(`\begin{problem}`)
			inProblem = true
			continue
		case strings.HasPrefix(input[i:], `\end{problem}`):
			out.WriteString(`\end{problem}`)
			i += len(`\end{problem}`)
			inProblem = false
			continue
		case isProblemCommandAt(input, i):
			if inProblem {
				appendProblemEnd(&out)
				changes = append(changes, envChange{kind: "insert_end_problem", path: path, line: lineNumberAt(input, i), text: `\problem`})
			}
			out.WriteString(`\begin{problem}`)
			changes = append(changes, envChange{kind: "problem_to_env", path: path, line: lineNumberAt(input, i), text: `\problem`})
			i += len(`\problem`)
			i = skipInlineProblemSpace(input, i, &out)
			inProblem = true
			continue
		case inProblem && isProblemBoundaryAt(input, i):
			appendProblemEnd(&out)
			changes = append(changes, envChange{kind: "insert_end_problem", path: path, line: lineNumberAt(input, i), text: boundarySnippet(input[i:])})
			inProblem = false
			continue
		default:
			out.WriteByte(input[i])
			i++
		}
	}
	if inProblem {
		appendProblemEnd(&out)
		changes = append(changes, envChange{kind: "insert_end_problem", path: path, line: lineNumberAt(input, len(input)), text: "EOF"})
	}
	return out.String(), changes
}

func isProblemCommandAt(s string, pos int) bool {
	return strings.HasPrefix(s[pos:], `\problem`) && commandBoundary(s[pos:], len(`\problem`))
}

func isProblemBoundaryAt(s string, pos int) bool {
	for _, boundary := range []string{
		`\begin{answer}`,
		`\begin{solution}`,
		`\chapter`,
		`\section`,
		`\additionalproblemsection`,
		`\referenceproblemsection`,
		`\optionalproblemsection`,
	} {
		if strings.HasPrefix(s[pos:], boundary) && commandBoundary(s[pos:], len(boundary)) {
			return true
		}
	}
	return false
}

func boundarySnippet(s string) string {
	if len(s) > 40 {
		s = s[:40]
	}
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		s = s[:idx]
	}
	return strings.TrimSpace(s)
}

func appendProblemEnd(out *strings.Builder) {
	text := out.String()
	for strings.HasSuffix(text, " ") || strings.HasSuffix(text, "\t") {
		text = text[:len(text)-1]
	}
	out.Reset()
	out.WriteString(text)
	if !strings.HasSuffix(text, "\n") {
		out.WriteString("\n")
	}
	out.WriteString(`\end{problem}`)
	out.WriteString("\n\n")
}

func skipInlineProblemSpace(input string, pos int, out *strings.Builder) int {
	start := pos
	for pos < len(input) && (input[pos] == ' ' || input[pos] == '\t') {
		pos++
	}
	if pos > start && pos < len(input) && input[pos] != '\n' && input[pos] != '\r' {
		out.WriteString("\n")
		return pos
	}
	return start
}

func normalizeEnvBody(body string) string {
	body = strings.Trim(body, "\n")
	body = strings.TrimRight(body, " \t")
	return body
}

func findBalancedBraceEnd(s string, open int) (int, bool) {
	if open >= len(s) || s[open] != '{' {
		return 0, false
	}
	depth := 0
	for i := open; i < len(s); {
		if s[i] == '\\' {
			i++
			if i < len(s) {
				_, size := utf8.DecodeRuneInString(s[i:])
				i += size
			}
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
		_, size := utf8.DecodeRuneInString(s[i:])
		i += size
	}
	return 0, false
}

func skipHorizontalSpace(s string, pos int) int {
	for pos < len(s) && (s[pos] == ' ' || s[pos] == '\t') {
		pos++
	}
	return pos
}

func commandBoundary(s string, end int) bool {
	if end >= len(s) {
		return true
	}
	r, _ := utf8.DecodeRuneInString(s[end:])
	return !unicode.IsLetter(r)
}

func isInEnvLineComment(s string, pos int) bool {
	lineStart := strings.LastIndexByte(s[:pos], '\n') + 1
	for i := lineStart; i < pos; i++ {
		if s[i] == '%' && !isEnvEscaped(s, i) {
			return true
		}
	}
	return false
}

func isEnvEscaped(s string, pos int) bool {
	backslashes := 0
	for i := pos - 1; i >= 0 && s[i] == '\\'; i-- {
		backslashes++
	}
	return backslashes%2 == 1
}

func lineNumberAt(s string, pos int) int {
	if pos > len(s) {
		pos = len(s)
	}
	return strings.Count(s[:pos], "\n") + 1
}

func backupEnvOriginal(path string, data []byte, backupRoot string) error {
	rel, err := filepath.Rel("content", path)
	if err != nil || strings.HasPrefix(rel, "..") {
		rel = filepath.Base(path)
	}
	backupPath := filepath.Join(backupRoot, rel)
	if err := os.MkdirAll(filepath.Dir(backupPath), 0755); err != nil {
		return err
	}
	return os.WriteFile(backupPath, data, 0644)
}

func truncateEnv(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

func exitEnvErr(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}
