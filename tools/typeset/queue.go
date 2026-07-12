package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ---- types ----

type manifestRow struct {
	ContentPath string
	SourcePDF   string
	Status      string // unprocessed | processing | completed
	AgentID     string // agent UUID or "-"
}

type eventRow struct {
	Timestamp   string
	Event       string // activate | complete | pass | block | risk
	ContentPath string
	AgentID     string
	Reason      string
}

// ---- main ----

func main() {
	manifestPath := flag.String("manifest", "tools/typeset/manifest.tsv", "manifest TSV path")
	eventsPath := flag.String("events", "tools/typeset/events.tsv", "events TSV path")
	worklistPath := flag.String("worklist", "", "worklist TSV (required for -init)")
	maxActive := flag.Int("max-active", 32, "max concurrent agents")
	staleMin := flag.Int("stale-min", 30, "stale timeout minutes")
	initFlag := flag.Bool("init", false, "initialize manifest from worklist")
	syncWorklist := flag.Bool("sync-worklist", false, "append worklist rows missing from an existing manifest")
	sortOrder := flag.String("sort", "asc", "candidate sort: asc (old→new) or desc (new→old)")
	flag.Parse()

	if *initFlag {
		if *worklistPath == "" {
			fmt.Fprintln(os.Stderr, "-init requires -worklist")
			os.Exit(2)
		}
		if err := initManifest(*worklistPath, *manifestPath, *eventsPath); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		fmt.Fprintf(os.Stderr, "initialized %s\n", *manifestPath)
		return
	}
	if *syncWorklist {
		if *worklistPath == "" {
			fmt.Fprintln(os.Stderr, "-sync-worklist requires -worklist")
			os.Exit(2)
		}
		manifest, err := readManifest(*manifestPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		worklist, err := readWorklist(*worklistPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		manifest, added := appendMissingWorklistRows(manifest, worklist)
		if err := writeManifest(*manifestPath, manifest); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		fmt.Fprintf(os.Stderr, "synced %s added=%d\n", *manifestPath, added)
	}

	plan, err := runQueue(*manifestPath, *eventsPath, *worklistPath, *maxActive, *staleMin, *sortOrder)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	for _, w := range plan.Warnings {
		fmt.Fprintf(os.Stderr, "stale\t%s\t%s\t%dmin\n", w.AgentID, w.ContentPath, w.AgeMin)
	}
	fmt.Fprintf(os.Stderr, "active=%d free=%d candidates=%d stale=%d\n",
		plan.ActiveCount, plan.FreeSlots, len(plan.Candidates), len(plan.Warnings))

	for _, c := range plan.Candidates {
		fmt.Printf("%s\t%s\n", c.ContentPath, c.SourcePDF)
	}

	if err := writeManifest(*manifestPath, plan.Manifest); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}

func appendMissingWorklistRows(manifest, worklist []manifestRow) ([]manifestRow, int) {
	seen := make(map[string]bool, len(manifest))
	for _, row := range manifest {
		seen[row.ContentPath] = true
	}
	added := 0
	for _, row := range worklist {
		if seen[row.ContentPath] {
			continue
		}
		manifest = append(manifest, manifestRow{
			ContentPath: row.ContentPath,
			SourcePDF:   row.SourcePDF,
			Status:      "unprocessed",
			AgentID:     "-",
		})
		seen[row.ContentPath] = true
		added++
	}
	return manifest, added
}

// ---- init ----

func initManifest(worklistPath, manifestPath, eventsPath string) error {
	if _, err := os.Stat(manifestPath); err == nil {
		return fmt.Errorf("manifest already exists: %s (delete it first or run without -init)", manifestPath)
	}

	rows, err := readWorklist(worklistPath)
	if err != nil {
		return err
	}

	manifest := make([]manifestRow, 0, len(rows))
	for _, r := range rows {
		manifest = append(manifest, manifestRow{
			ContentPath: r.ContentPath,
			SourcePDF:   r.SourcePDF,
			Status:      "unprocessed",
			AgentID:     "-",
		})
	}

	if err := writeManifest(manifestPath, manifest); err != nil {
		return err
	}
	return writeEvents(eventsPath, nil)
}

// ---- queue logic ----

type queuePlan struct {
	ActiveCount int
	FreeSlots   int
	Candidates  []manifestRow
	Manifest    []manifestRow
	Warnings    []staleWarning
}

type staleWarning struct {
	AgentID     string
	ContentPath string
	AgeMin      int64
}

func runQueue(manifestPath, eventsPath, worklistPath string, maxActive, staleMin int, sortOrder string) (queuePlan, error) {
	manifest, err := readManifest(manifestPath)
	if err != nil {
		return queuePlan{}, err
	}

	events, err := readEvents(eventsPath)
	if err != nil {
		return queuePlan{}, err
	}

	// Apply events to manifest
	manifest = applyEvents(manifest, events)

	// Build index
	byPath := map[string]int{}
	for i, row := range manifest {
		byPath[row.ContentPath] = i
	}

	// Count active
	activeCount := 0
	warnings := []staleWarning{}
	now := time.Now()
	for _, row := range manifest {
		if row.AgentID != "" && row.AgentID != "-" {
			activeCount++
			if staleMin > 0 {
				if ageMin, ok := agentAgeMinutes(row.AgentID, now); ok && ageMin >= int64(staleMin) {
					warnings = append(warnings, staleWarning{
						AgentID:     row.AgentID,
						ContentPath: row.ContentPath,
						AgeMin:      ageMin,
					})
				}
			}
		}
	}

	freeSlots := maxActive - activeCount
	if freeSlots < 0 {
		freeSlots = 0
	}

	// Build worklist order
	order := map[string]int{}
	if worklistPath != "" {
		workRows, err := readWorklist(worklistPath)
		if err == nil {
			for i, r := range workRows {
				order[r.ContentPath] = i
			}
		}
	}

	// Select candidates
	candidates := []manifestRow{}
	for _, row := range manifest {
		if row.Status == "completed" {
			continue
		}
		if row.AgentID != "" && row.AgentID != "-" {
			continue // active
		}
		if len(candidates) >= freeSlots {
			break
		}
		candidates = append(candidates, row)
	}

	// Sort candidates by worklist order
	sort.SliceStable(candidates, func(i, j int) bool {
		oi, oki := order[candidates[i].ContentPath]
		oj, okj := order[candidates[j].ContentPath]
		if !oki {
			oi = int(^uint(0) >> 1)
		}
		if !okj {
			oj = int(^uint(0) >> 1)
		}
		if sortOrder == "desc" {
			return oi > oj
		}
		return oi < oj
	})

	return queuePlan{
		ActiveCount: activeCount,
		FreeSlots:   freeSlots,
		Candidates:  candidates,
		Manifest:    manifest,
		Warnings:    warnings,
	}, nil
}

// ---- event application ----

func applyEvents(manifest []manifestRow, events []eventRow) []manifestRow {
	byPath := map[string]int{}
	for i, row := range manifest {
		byPath[row.ContentPath] = i
	}

	for _, ev := range events {
		idx, ok := byPath[ev.ContentPath]
		if !ok {
			continue
		}
		row := &manifest[idx]

		switch ev.Event {
		case "activate":
			if row.Status != "completed" {
				row.Status = "processing"
				row.AgentID = ev.AgentID
			}
		case "complete":
			if row.AgentID == ev.AgentID || ev.AgentID == "" {
				row.AgentID = "-"
			}
		case "pass":
			if row.AgentID == ev.AgentID {
				row.Status = "completed"
				row.AgentID = "-"
			}
		case "block":
			row.AgentID = "-"
		case "risk":
			// no manifest change, reason in events only
		}
	}
	return manifest
}

func agentAgeMinutes(agentID string, now time.Time) (int64, bool) {
	hex := strings.ReplaceAll(agentID, "-", "")
	if len(hex) < 12 {
		return 0, false
	}
	ms, err := strconv.ParseInt(hex[:12], 16, 64)
	if err != nil {
		return 0, false
	}
	age := now.UnixMilli() - ms
	if age < 0 {
		return 0, false
	}
	return age / 60000, true
}

// ---- file I/O ----

func readManifest(path string) ([]manifestRow, error) {
	lines, err := readLines(path)
	if err != nil {
		return nil, err
	}
	rows := make([]manifestRow, 0, len(lines))
	for i, line := range lines {
		if i == 0 && strings.HasPrefix(line, "content_path") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) < 4 {
			continue
		}
		rows = append(rows, manifestRow{
			ContentPath: f[0],
			SourcePDF:   f[1],
			Status:      f[2],
			AgentID:     f[3],
		})
	}
	return rows, nil
}

func writeManifest(path string, rows []manifestRow) error {
	var b strings.Builder
	b.WriteString("content_path\tsource_pdf\tstatus\tactive_agent_id\n")
	for _, row := range rows {
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\n", row.ContentPath, row.SourcePDF, row.Status, row.AgentID)
	}
	return os.WriteFile(path, []byte(b.String()), 0644)
}

func readEvents(path string) ([]eventRow, error) {
	lines, err := readLines(path)
	if err != nil {
		return nil, err
	}
	rows := make([]eventRow, 0, len(lines))
	for _, line := range lines {
		if strings.HasPrefix(line, "timestamp") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) < 5 {
			continue
		}
		rows = append(rows, eventRow{
			Timestamp:   f[0],
			Event:       f[1],
			ContentPath: f[2],
			AgentID:     f[3],
			Reason:      f[4],
		})
	}
	return rows, nil
}

func writeEvents(path string, rows []eventRow) error {
	if _, err := os.Stat(path); err == nil {
		return nil // never overwrite existing events
	}
	var b strings.Builder
	b.WriteString("timestamp\tevent\tcontent_path\tagent_id\treason\n")
	for _, row := range rows {
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t%s\n", row.Timestamp, row.Event, row.ContentPath, row.AgentID, row.Reason)
	}
	return os.WriteFile(path, []byte(b.String()), 0644)
}

func readWorklist(path string) ([]manifestRow, error) {
	lines, err := readLines(path)
	if err != nil {
		return nil, err
	}
	if len(lines) == 0 {
		return nil, nil
	}
	header := strings.Split(lines[0], "\t")
	ci, si := -1, -1
	for i, h := range header {
		switch h {
		case "content_path":
			ci = i
		case "source_pdf":
			si = i
		}
	}
	if ci < 0 || si < 0 {
		return nil, fmt.Errorf("worklist missing content_path or source_pdf column")
	}
	rows := make([]manifestRow, 0, len(lines)-1)
	for _, line := range lines[1:] {
		f := strings.Split(line, "\t")
		if len(f) <= ci || len(f) <= si || f[si] == "" {
			continue
		}
		rows = append(rows, manifestRow{
			ContentPath: f[ci],
			SourcePDF:   f[si],
			Status:      "unprocessed",
			AgentID:     "-",
		})
	}
	return rows, nil
}

func readLines(path string) ([]string, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var lines []string
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		lines = append(lines, line)
	}
	return lines, scanner.Err()
}
