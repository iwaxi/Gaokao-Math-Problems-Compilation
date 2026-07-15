package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	eventPath := flag.String("event-file", ".codex/precision/precision_events.tsv", "precision queue event TSV")
	flag.Parse()

	args := flag.Args()
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: precision_event [-event-file path] <close|activate|fresh|fresh-remove|pass|risk|block> fields...")
		os.Exit(2)
	}

	line, err := precisionEventLine(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err := appendPrecisionEvent(*eventPath, line); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}

func precisionEventLine(args []string) (string, error) {
	kind := args[0]
	fields := args[1:]

	for _, field := range fields {
		if strings.ContainsAny(field, "\t\n\r") {
			return "", fmt.Errorf("event field contains TSV control character: %q", field)
		}
	}

	switch kind {
	case "close":
		if len(fields) != 1 {
			return "", fmt.Errorf("close event needs 1 field: agent_id")
		}
	case "activate":
		if len(fields) != 2 {
			return "", fmt.Errorf("activate event needs 2 fields: agent_id content_path")
		}
	case "fresh":
		if len(fields) != 2 && len(fields) != 3 {
			return "", fmt.Errorf("fresh event needs 2 or 3 fields: content_path [source_pdf] reason")
		}
	case "fresh-remove":
		if len(fields) != 1 {
			return "", fmt.Errorf("fresh-remove event needs 1 field: content_path")
		}
	case "pass", "risk", "block":
		if len(fields) != 2 {
			return "", fmt.Errorf("%s event needs 2 fields: content_path reason", kind)
		}
	default:
		return "", fmt.Errorf("unknown precision queue event kind: %s", kind)
	}

	return strings.Join(args, "\t"), nil
}

func appendPrecisionEvent(path string, line string) error {
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintln(f, line)
	return err
}
