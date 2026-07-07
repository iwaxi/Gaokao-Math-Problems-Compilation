package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type figureMove struct {
	path      string
	line      int
	figure    string
	blockSize int
}

type pendingFigureBlock struct {
	lines  []string
	line   int
	figure string
}

func main() {
	root := flag.String("root", "content", "TeX content root or file")
	activePath := flag.String("active", ".codex/precision/precision_active_known.tsv", "active files to skip")
	write := flag.Bool("write", false, "write changes")
	flag.Parse()

	active, err := readActivePaths(*activePath)
	if err != nil {
		exitMoveErr(err)
	}
	files, err := collectMoveTexFiles(*root)
	if err != nil {
		exitMoveErr(err)
	}

	var moves []figureMove
	for _, file := range files {
		if active[file] {
			continue
		}
		changed, fileMoves, err := moveConditionFiguresInFile(file, *write)
		if err != nil {
			exitMoveErr(err)
		}
		if changed {
			moves = append(moves, fileMoves...)
		}
	}
	for _, move := range moves {
		fmt.Printf("%s:%d\t%s\tlines=%d\n", move.path, move.line, move.figure, move.blockSize)
	}
}

func readActivePaths(path string) (map[string]bool, error) {
	active := map[string]bool{}
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return active, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Split(scanner.Text(), "\t")
		if len(fields) >= 2 && strings.HasPrefix(fields[1], "content/") {
			active[fields[1]] = true
		}
	}
	return active, scanner.Err()
}

func collectMoveTexFiles(root string) ([]string, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{root}, nil
	}
	var files []string
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if strings.HasSuffix(path, ".tex") {
			files = append(files, path)
		}
		return nil
	})
	sort.Strings(files)
	return files, err
}

func moveConditionFiguresInFile(path string, write bool) (bool, []figureMove, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return false, nil, err
	}
	lines := strings.Split(string(data), "\n")
	out := make([]string, 0, len(lines))
	var moves []figureMove
	changed := false

	for i := 0; i < len(lines); {
		if !strings.Contains(lines[i], `\begin{problem}`) {
			out = append(out, lines[i])
			i++
			continue
		}
		start := i
		end := i + 1
		for end < len(lines) && !strings.Contains(lines[end], `\end{problem}`) {
			end++
		}
		if end < len(lines) {
			end++
		}
		block := append([]string(nil), lines[start:end]...)
		newBlock, blockMoves := moveConditionFiguresInProblem(path, start, block)
		if len(blockMoves) > 0 {
			changed = true
			moves = append(moves, blockMoves...)
			block = newBlock
		}
		out = append(out, block...)
		i = end
	}

	if changed && write {
		if err := os.WriteFile(path, []byte(strings.Join(out, "\n")), 0644); err != nil {
			return false, nil, err
		}
	}
	return changed, moves, nil
}

func moveConditionFiguresInProblem(path string, lineBase int, block []string) ([]string, []figureMove) {
	var pending []pendingFigureBlock
	var kept []string
	var moves []figureMove
	sawEnumerateAfterFigure := false
	sawTextBeforeFigure := false
	choicesIndex := -1

	for i := 0; i < len(block); {
		trimmed := strings.TrimSpace(block[i])
		if strings.Contains(block[i], `\choices`) || strings.Contains(block[i], `\choiceentry`) {
			choicesIndex = len(kept)
		}
		if startsFigureLine(block[i]) {
			j := i + 1
			for j < len(block) && strings.TrimSpace(block[j]) == "" {
				j++
			}
			if sawTextBeforeFigure {
				pending = append(pending, pendingFigureBlock{
					lines:  append([]string(nil), block[i:j]...),
					line:   lineBase + i + 1,
					figure: strings.TrimSpace(block[i]),
				})
			} else {
				kept = append(kept, block[i:j]...)
			}
			i = j
			continue
		}
		if len(pending) > 0 && strings.Contains(block[i], `\begin{enumerate}`) {
			sawEnumerateAfterFigure = true
		}
		if !isStructuralOnlyMoveLine(trimmed) {
			sawTextBeforeFigure = true
		}
		kept = append(kept, block[i])
		i++
	}
	if len(pending) == 0 {
		return block, nil
	}

	insert := -1
	if choicesIndex >= 0 {
		insert = choicesIndex
	} else if sawEnumerateAfterFigure {
		for i, line := range kept {
			if strings.Contains(line, `\end{problem}`) {
				insert = i
				break
			}
		}
	}
	if insert < 0 {
		return block, nil
	}
	for insert > 0 && strings.TrimSpace(kept[insert-1]) == "" {
		insert--
	}
	endProblem := insert
	for endProblem < len(kept) && !strings.Contains(kept[endProblem], `\end{problem}`) {
		endProblem++
	}
	replacement := make([]string, 0, len(kept)+len(pending)+1)
	replacement = append(replacement, kept[:insert]...)
	if insert > 0 && strings.TrimSpace(replacement[len(replacement)-1]) != "" {
		replacement = append(replacement, "")
	}
	for _, item := range pending {
		replacement = append(replacement, trimTrailingBlankLines(item.lines)...)
		replacement = append(replacement, "")
		moves = append(moves, figureMove{path: path, line: item.line, figure: item.figure, blockSize: len(item.lines)})
	}
	replacement = append(replacement, kept[endProblem:]...)
	return replacement, moves
}

func isStructuralOnlyMoveLine(line string) bool {
	switch {
	case line == "",
		strings.HasPrefix(line, `\begin{problem}`),
		strings.HasPrefix(line, `\end{problem}`),
		strings.HasPrefix(line, `\begin{enumerate}`),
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

func startsFigureLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	return strings.HasPrefix(trimmed, `\bitmapfigure`) ||
		strings.HasPrefix(trimmed, `\includegraphics`) ||
		strings.HasPrefix(trimmed, `\begin{center}\bitmapfigure`) ||
		strings.HasPrefix(trimmed, `\begin{center}\includegraphics`)
}

func trimTrailingBlankLines(lines []string) []string {
	end := len(lines)
	for end > 0 && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	return lines[:end]
}

func exitMoveErr(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
