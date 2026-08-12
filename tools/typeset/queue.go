package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/DxAThing/Gaokao-Math-Problems-Compilation/tools/typeset/baseline"
)

// ---- types ----

type manifestRow struct {
	ContentPath string
	SourcePDF   string
	Status      string // unprocessed | processing | completed
	AgentID     string // agent ID or "-"
}

type eventRow struct {
	Timestamp   string
	Event       string // activate | complete | pass | block | risk | reopen | retire | restore | reassign
	ContentPath string
	AgentID     string
	Reason      string
}

// ---- main ----

func main() {
	manifestPath := flag.String("manifest", "tools/typeset/manifest.tsv", "manifest TSV path")
	eventsPath := flag.String("events", "tools/typeset/events.tsv", "events TSV path")
	worklistPath := flag.String("worklist", "", "worklist TSV (required for queue runs and -init)")
	maxActive := flag.Int("max-active", 64, "max concurrent agents")
	staleMin := flag.Int("stale-min", 30, "stale timeout minutes")
	initFlag := flag.Bool("init", false, "initialize manifest from worklist")
	syncWorklist := flag.Bool("sync-worklist", false, "append worklist rows missing from an existing manifest")
	sortOrder := flag.String("sort", "asc", "candidate sort: asc (old→new) or desc (new→old)")
	appendEventFlag := flag.String("append-event", "", "append queue event: activate, complete, pass, block, risk, reopen, retire, restore, or reassign")
	eventContent := flag.String("content-path", "", "content path for -append-event")
	eventAgent := flag.String("agent-id", "", "agent ID for -append-event")
	eventReason := flag.String("reason", "", "reason for -append-event")
	flag.Parse()

	if *appendEventFlag != "" {
		ev := eventRow{
			Timestamp:   time.Now().Format(time.RFC3339),
			Event:       *appendEventFlag,
			ContentPath: *eventContent,
			AgentID:     *eventAgent,
			Reason:      *eventReason,
		}
		var err error
		ev, err = prepareAppendEvent(".", ev)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		if err := appendEvent(*eventsPath, ev); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		return
	}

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
		fmt.Fprintln(os.Stderr, formatStaleWarning(w))
	}
	fmt.Fprintln(os.Stderr, formatQueueSummary(plan))

	for _, c := range plan.Candidates {
		fmt.Printf("%s\t%s\n", c.ContentPath, c.SourcePDF)
	}

	if err := writeManifest(*manifestPath, plan.Manifest); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}

func prepareAppendEvent(repoRoot string, row eventRow) (eventRow, error) {
	if row.Event != "activate" {
		return row, nil
	}
	reason, err := baseline.Attach(
		repoRoot,
		row.ContentPath,
		row.Reason,
	)
	if err != nil {
		return eventRow{}, err
	}
	row.Reason = reason
	return row, nil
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
	if _, err := os.Stat(eventsPath); err == nil {
		return fmt.Errorf("events already exists: %s (preserve it and restore the matching manifest)", eventsPath)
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

func formatQueueSummary(plan queuePlan) string {
	return fmt.Sprintf("active_count=%d free_slots=%d candidates=%d stale=%d",
		plan.ActiveCount, plan.FreeSlots, len(plan.Candidates), len(plan.Warnings))
}

func formatStaleWarning(w staleWarning) string {
	return fmt.Sprintf("queue_warning\tstale_active_agent=%s\tpath=%s\tage_min=%d",
		w.AgentID, w.ContentPath, w.AgeMin)
}

func runQueue(manifestPath, eventsPath, worklistPath string, maxActive, staleMin int, sortOrder string) (queuePlan, error) {
	if worklistPath == "" {
		return queuePlan{}, fmt.Errorf("queue run requires -worklist")
	}
	if sortOrder != "asc" && sortOrder != "desc" {
		return queuePlan{}, fmt.Errorf("invalid -sort %q: want asc or desc", sortOrder)
	}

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
				if ageMin, ok := activeAgeMinutes(events, row.ContentPath, row.AgentID, now); ok && ageMin >= int64(staleMin) {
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
	workRows, err := readWorklist(worklistPath)
	if err != nil {
		return queuePlan{}, err
	}
	order := map[string]int{}
	for i, r := range workRows {
		order[r.ContentPath] = i
	}

	// Collect all eligible rows so the limit is applied after ordering.
	candidates := []manifestRow{}
	for _, row := range manifest {
		if row.Status == "completed" {
			continue
		}
		if row.AgentID != "" && row.AgentID != "-" {
			continue // active
		}
		candidates = append(candidates, row)
	}

	// Sort candidates by worklist order
	sort.SliceStable(candidates, func(i, j int) bool {
		oi, oki := order[candidates[i].ContentPath]
		oj, okj := order[candidates[j].ContentPath]
		if !oki && !okj {
			return false
		}
		if !oki {
			return false
		}
		if !okj {
			return true
		}
		if sortOrder == "desc" {
			return oi > oj
		}
		return oi < oj
	})
	if len(candidates) > freeSlots {
		candidates = candidates[:freeSlots]
	}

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
	retired := map[string]bool{}
	for i, row := range manifest {
		byPath[row.ContentPath] = i
	}

	for _, ev := range events {
		if ev.Event == "restore" {
			if strings.TrimSpace(ev.Reason) == "" {
				continue
			}
			row := manifestRow{
				ContentPath: ev.ContentPath,
				SourcePDF:   ev.Reason,
				Status:      "unprocessed",
				AgentID:     "-",
			}
			if idx, ok := byPath[ev.ContentPath]; ok {
				manifest[idx] = row
			} else {
				manifest = append(manifest, row)
				byPath[ev.ContentPath] = len(manifest) - 1
			}
			delete(retired, ev.ContentPath)
			continue
		}
		if retired[ev.ContentPath] {
			continue
		}
		idx, ok := byPath[ev.ContentPath]
		if !ok {
			continue
		}
		row := &manifest[idx]

		switch ev.Event {
		case "retire":
			manifest = append(manifest[:idx], manifest[idx+1:]...)
			delete(byPath, ev.ContentPath)
			for path, position := range byPath {
				if position > idx {
					byPath[path] = position - 1
				}
			}
			retired[ev.ContentPath] = true
		case "reassign":
			row.SourcePDF = ev.Reason
		case "reopen":
			if row.Status == "completed" {
				row.Status = "processing"
				row.AgentID = "-"
			}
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

func activeAgeMinutes(events []eventRow, contentPath, agentID string, now time.Time) (int64, bool) {
	for i := len(events) - 1; i >= 0; i-- {
		ev := events[i]
		if ev.Event != "activate" || ev.ContentPath != contentPath || ev.AgentID != agentID {
			continue
		}
		activatedAt, err := time.Parse(time.RFC3339, ev.Timestamp)
		if err != nil || activatedAt.After(now) {
			return 0, false
		}
		return int64(now.Sub(activatedAt) / time.Minute), true
	}
	return 0, false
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

func appendEvent(path string, row eventRow) error {
	allowed := map[string]bool{"activate": true, "complete": true, "pass": true, "block": true, "risk": true, "reopen": true, "retire": true, "restore": true, "reassign": true}
	if !allowed[row.Event] {
		return fmt.Errorf("invalid event %q", row.Event)
	}
	if row.ContentPath == "" || row.AgentID == "" {
		return fmt.Errorf("-append-event requires -content-path and -agent-id")
	}
	if (row.Event == "reopen" || row.Event == "retire" || row.Event == "restore" || row.Event == "reassign") && strings.TrimSpace(row.Reason) == "" {
		return fmt.Errorf("%s event requires non-empty -reason", row.Event)
	}
	for _, field := range []string{row.Timestamp, row.Event, row.ContentPath, row.AgentID, row.Reason} {
		if strings.ContainsAny(field, "\t\r\n") {
			return fmt.Errorf("event field contains TSV control character")
		}
	}
	if err := writeEvents(path, nil); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "%s\t%s\t%s\t%s\t%s\n", row.Timestamp, row.Event, row.ContentPath, row.AgentID, row.Reason)
	return err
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
		line := strings.TrimSuffix(scanner.Text(), "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		lines = append(lines, line)
	}
	return lines, scanner.Err()
}
