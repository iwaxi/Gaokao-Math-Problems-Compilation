package main

import (
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type balanceHit struct {
	path string
	line int
	msg  string
}

type envFrame struct {
	name string
	line int
}

var envTokenRE = regexp.MustCompile(`\\(begin|end)\{([A-Za-z*]+)\}`)

func main() {
	root := flag.String("root", "content", "TeX root or file")
	maxPrint := flag.Int("max", 120, "maximum hits to print")
	flag.Parse()

	files, err := collectBalanceFiles(*root)
	if err != nil {
		exitBalanceErr(err)
	}

	var hits []balanceHit
	for _, file := range files {
		fileHits, err := scanBalanceFile(file)
		if err != nil {
			exitBalanceErr(err)
		}
		hits = append(hits, fileHits...)
	}

	fmt.Printf("scanned_files=%d\n", len(files))
	fmt.Printf("hits=%d\n", len(hits))
	for i, hit := range hits {
		if i >= *maxPrint {
			fmt.Printf("... %d more\n", len(hits)-i)
			break
		}
		fmt.Printf("%s:%d: %s\n", hit.path, hit.line, hit.msg)
	}
	if len(hits) > 0 {
		os.Exit(1)
	}
}

func collectBalanceFiles(root string) ([]string, error) {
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

func scanBalanceFile(path string) ([]balanceHit, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	lines := strings.Split(string(data), "\n")
	var hits []balanceHit
	var stack []envFrame
	for i, line := range lines {
		lineNo := i + 1
		code := stripLineComment(line)
		for _, match := range envTokenRE.FindAllStringSubmatchIndex(code, -1) {
			kind := code[match[2]:match[3]]
			name := code[match[4]:match[5]]
			if !trackedEnv(name) {
				continue
			}
			if kind == "begin" {
				stack = append(stack, envFrame{name: name, line: lineNo})
				continue
			}
			if len(stack) == 0 {
				hits = append(hits, balanceHit{path: path, line: lineNo, msg: `orphan \end{` + name + `}`})
				continue
			}
			top := stack[len(stack)-1]
			if top.name == name {
				stack = stack[:len(stack)-1]
				continue
			}
			hits = append(hits, balanceHit{
				path: path,
				line: lineNo,
				msg:  fmt.Sprintf(`\end{%s} while \begin{%s} from line %d is still open`, name, top.name, top.line),
			})
			for len(stack) > 0 && stack[len(stack)-1].name != name {
				stack = stack[:len(stack)-1]
			}
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}

	for _, frame := range stack {
		hits = append(hits, balanceHit{path: path, line: frame.line, msg: `unclosed \begin{` + frame.name + `}`})
	}
	return hits, nil
}

func trackedEnv(name string) bool {
	switch name {
	case "problem", "answer", "solution", "enumerate", "circlelist", "choices", "parts", "subparts":
		return true
	default:
		return false
	}
}

func stripLineComment(line string) string {
	for i := 0; i < len(line); i++ {
		if line[i] == '%' && (i == 0 || line[i-1] != '\\') {
			return line[:i]
		}
	}
	return line
}

func exitBalanceErr(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(2)
}
