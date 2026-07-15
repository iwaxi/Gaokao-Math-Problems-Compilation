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

type precisionQueueOptions struct {
	WorklistPath string
	ActivePath   string
	PassedPath   string
	FreshPath    string
	BlockedPath  string
	RiskPath     string
	ManifestPath string
	MaxActive    int
	Limit        int
	StaleMinutes int
	Now          time.Time
}

type precisionQueuePlan struct {
	ActiveCount int
	FreeSlots   int
	Candidates  []precisionQueueCandidate
	Manifest    []precisionManifestRow
	Errors      []string
	Warnings    []string
}

type precisionQueueCandidate struct {
	ContentPath string
	SourcePDF   string
	Reason      string
}

type precisionManifestRow struct {
	ContentPath string
	SourcePDF   string
	Status      string
	Reason      string
	AgentID     string
}

func main() {
	worklistPath := flag.String("worklist", "tmp/precision_worklist_old_to_new.tsv", "old-to-new precision worklist TSV")
	activePath := flag.String("active", ".codex/precision/precision_active_known.tsv", "active agent TSV")
	passedPath := flag.String("passed", ".codex/precision/precision_passed.tsv", "passed file TSV")
	freshPath := flag.String("fresh", ".codex/precision/precision_fresh_review_queue.tsv", "fresh-review queue TSV")
	blockedPath := flag.String("blocked", ".codex/precision/precision_blocked.tsv", "blocked file TSV")
	manifestPath := flag.String("manifest", ".codex/precision/precision_manifest.tsv", "projected precision manifest TSV")
	riskPath := flag.String("risk", ".codex/precision/precision_structural_risks.tsv", "structural risk TSV")
	eventPath := flag.String("event-file", ".codex/precision/precision_events.tsv", "precision queue event TSV to apply before planning")
	maxActive := flag.Int("max-active", 32, "maximum active subagents")
	limit := flag.Int("limit", 0, "maximum candidates; 0 means free slots")
	staleMinutes := flag.Int("stale-min", 30, "warn when active UUIDv7 agent age reaches this many minutes; 0 disables")
	flag.Parse()

	if *eventPath != "" {
		if err := applyPrecisionQueueEvents(precisionQueueEventOptions{
			EventPath:    *eventPath,
			WorklistPath: *worklistPath,
			ActivePath:   *activePath,
			PassedPath:   *passedPath,
			FreshPath:    *freshPath,
			BlockedPath:  *blockedPath,
			RiskPath:     *riskPath,
		}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}

	plan, err := buildPrecisionQueuePlan(precisionQueueOptions{
		WorklistPath: *worklistPath,
		ActivePath:   *activePath,
		PassedPath:   *passedPath,
		FreshPath:    *freshPath,
		BlockedPath:  *blockedPath,
		RiskPath:     *riskPath,
		ManifestPath: *manifestPath,
		MaxActive:    *maxActive,
		Limit:        *limit,
		StaleMinutes: *staleMinutes,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	for _, errText := range plan.Errors {
		fmt.Fprintf(os.Stderr, "queue_error\t%s\n", errText)
	}
	for _, warning := range plan.Warnings {
		fmt.Fprintf(os.Stderr, "queue_warning\t%s\n", warning)
	}
	fmt.Fprintf(os.Stderr, "active_count=%d free_slots=%d candidates=%d\n", plan.ActiveCount, plan.FreeSlots, len(plan.Candidates))
	for _, candidate := range plan.Candidates {
		fmt.Printf("%s\t%s\t%s\n", candidate.ContentPath, candidate.SourcePDF, candidate.Reason)
	}
	if *manifestPath != "" {
		if err := writePrecisionManifest(*manifestPath, plan.Manifest); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}
	if len(plan.Errors) > 0 {
		os.Exit(1)
	}
}

func buildPrecisionQueuePlan(opts precisionQueueOptions) (precisionQueuePlan, error) {
	if opts.MaxActive <= 0 {
		opts.MaxActive = 32
	}
	activeRows, err := readActivePrecisionRows(opts.ActivePath)
	if err != nil {
		return precisionQueuePlan{}, err
	}
	passed, err := readPrecisionPathReasonMap(opts.PassedPath)
	if err != nil {
		return precisionQueuePlan{}, err
	}
	blocked, err := readPrecisionPathReasonMap(opts.BlockedPath)
	if err != nil {
		return precisionQueuePlan{}, err
	}
	risks, err := readPrecisionPathReasonMap(opts.RiskPath)
	if err != nil {
		return precisionQueuePlan{}, err
	}
	for path := range risks {
		delete(passed, path)
	}
	freshRows, err := readFreshPrecisionRows(opts.FreshPath)
	if err != nil {
		return precisionQueuePlan{}, err
	}
	freshPaths := map[string]bool{}
	for _, row := range freshRows {
		freshPaths[row.ContentPath] = true
	}
	workRows, err := readWorklistPrecisionRows(opts.WorklistPath)
	if err != nil {
		return precisionQueuePlan{}, err
	}
	workOrder := map[string]int{}
	workSource := map[string]string{}
	for i, row := range workRows {
		workOrder[row.ContentPath] = i
		workSource[row.ContentPath] = row.SourcePDF
	}
	sortPrecisionCandidatesByWorklist(freshRows, workOrder)

	activeIDs := map[string]bool{}
	activePaths := map[string]bool{}
	errors := []string{}
	warnings := []string{}
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	for _, row := range activeRows {
		if activeIDs[row.id] {
			errors = append(errors, "duplicate_active_agent_id="+row.id)
		}
		if activePaths[row.path] {
			errors = append(errors, "duplicate_active_content_path="+row.path)
		}
		if _, ok := passed[row.path]; ok {
			errors = append(errors, "passed_file_still_active="+row.path)
		}
		if _, ok := blocked[row.path]; ok {
			errors = append(errors, "blocked_file_still_active="+row.path)
		}
		if freshPaths[row.path] {
			errors = append(errors, "fresh_file_still_active="+row.path)
		}
		if opts.StaleMinutes > 0 {
			if ageMinutes, ok := precisionAgentAgeMinutes(row.id, now); ok && ageMinutes >= int64(opts.StaleMinutes) {
				warnings = append(warnings, fmt.Sprintf("stale_active_agent=%s\tpath=%s\tage_min=%d", row.id, row.path, ageMinutes))
			}
		}
		activeIDs[row.id] = true
		activePaths[row.path] = true
	}
	if len(activeRows) > opts.MaxActive {
		errors = append(errors, "active_count_exceeds_max="+strconv.Itoa(len(activeRows)))
	}

	freeSlots := opts.MaxActive - len(activeRows)
	if freeSlots < 0 {
		freeSlots = 0
	}
	limit := opts.Limit
	if limit <= 0 || limit > freeSlots {
		limit = freeSlots
	}

	freshByPath := map[string]precisionQueueCandidate{}
	for _, row := range freshRows {
		if source := workSource[row.ContentPath]; source != "" {
			row.SourcePDF = source
		}
		freshByPath[row.ContentPath] = row
	}

	queuedFresh := map[string]bool{}
	candidates := []precisionQueueCandidate{}
	addCandidate := func(candidate precisionQueueCandidate) {
		if len(candidates) >= limit {
			return
		}
		_, alreadyPassed := passed[candidate.ContentPath]
		_, alreadyBlocked := blocked[candidate.ContentPath]
		if candidate.ContentPath == "" || activePaths[candidate.ContentPath] || alreadyPassed || alreadyBlocked {
			return
		}
		for _, existing := range candidates {
			if existing.ContentPath == candidate.ContentPath {
				return
			}
		}
		candidates = append(candidates, candidate)
	}

	for _, row := range workRows {
		if freshRow, ok := freshByPath[row.ContentPath]; ok {
			row = freshRow
			queuedFresh[row.ContentPath] = true
		}
		addCandidate(row)
	}
	for _, row := range freshRows {
		if queuedFresh[row.ContentPath] {
			continue
		}
		addCandidate(row)
	}

	return precisionQueuePlan{
		ActiveCount: len(activeRows),
		FreeSlots:   freeSlots,
		Candidates:  candidates,
		Manifest:    buildPrecisionManifestRows(workRows, freshRows, activeRows, passed, blocked, risks),
		Errors:      errors,
		Warnings:    warnings,
	}, nil
}

func precisionAgentAgeMinutes(agentID string, now time.Time) (int64, bool) {
	hexID := strings.ReplaceAll(agentID, "-", "")
	if len(hexID) < 12 {
		return 0, false
	}
	unixMillis, err := strconv.ParseInt(hexID[:12], 16, 64)
	if err != nil {
		return 0, false
	}
	ageMillis := now.UnixMilli() - unixMillis
	if ageMillis < 0 {
		return 0, false
	}
	return ageMillis / 60000, true
}

func sortPrecisionCandidatesByWorklist(rows []precisionQueueCandidate, order map[string]int) {
	const missingOrder = int(^uint(0) >> 1)
	sort.SliceStable(rows, func(i, j int) bool {
		oi, okI := order[rows[i].ContentPath]
		if !okI {
			oi = missingOrder
		}
		oj, okJ := order[rows[j].ContentPath]
		if !okJ {
			oj = missingOrder
		}
		if oi != oj {
			return oi < oj
		}
		return rows[i].ContentPath < rows[j].ContentPath
	})
}

type activePrecisionRow struct {
	id   string
	path string
}

func readActivePrecisionRows(path string) ([]activePrecisionRow, error) {
	lines, err := readPrecisionLines(path)
	if err != nil {
		return nil, err
	}
	rows := []activePrecisionRow{}
	for _, line := range lines {
		fields := strings.Split(line, "\t")
		if len(fields) < 2 {
			return nil, fmt.Errorf("active row needs 2 fields: %q", line)
		}
		rows = append(rows, activePrecisionRow{id: fields[0], path: fields[1]})
	}
	return rows, nil
}

func readPrecisionPathSet(path string) (map[string]bool, error) {
	lines, err := readPrecisionLines(path)
	if err != nil {
		return nil, err
	}
	paths := map[string]bool{}
	for _, line := range lines {
		fields := strings.Split(line, "\t")
		if fields[0] != "" {
			paths[fields[0]] = true
		}
	}
	return paths, nil
}

func readPrecisionPathReasonMap(path string) (map[string]string, error) {
	lines, err := readPrecisionLines(path)
	if err != nil {
		return nil, err
	}
	paths := map[string]string{}
	for _, line := range lines {
		fields := strings.Split(line, "\t")
		if fields[0] == "" {
			continue
		}
		reason := ""
		if len(fields) > 1 {
			reason = fields[1]
		}
		paths[fields[0]] = reason
	}
	return paths, nil
}

func readFreshPrecisionRows(path string) ([]precisionQueueCandidate, error) {
	lines, err := readPrecisionLines(path)
	if err != nil {
		return nil, err
	}
	rows := []precisionQueueCandidate{}
	for _, line := range lines {
		fields := strings.Split(line, "\t")
		if len(fields) < 3 {
			return nil, fmt.Errorf("fresh row needs 3 fields: %q", line)
		}
		rows = append(rows, precisionQueueCandidate{ContentPath: fields[0], SourcePDF: fields[1], Reason: fields[2]})
	}
	return rows, nil
}

func readWorklistPrecisionRows(path string) ([]precisionQueueCandidate, error) {
	lines, err := readPrecisionLines(path)
	if err != nil {
		return nil, err
	}
	if len(lines) == 0 {
		return nil, nil
	}
	header := strings.Split(lines[0], "\t")
	index := map[string]int{}
	for i, name := range header {
		index[name] = i
	}
	contentIndex, ok := index["content_path"]
	if !ok {
		return nil, fmt.Errorf("worklist missing content_path column")
	}
	sourceIndex, ok := index["source_pdf"]
	if !ok {
		return nil, fmt.Errorf("worklist missing source_pdf column")
	}
	rows := []precisionQueueCandidate{}
	for _, line := range lines[1:] {
		fields := strings.Split(line, "\t")
		if len(fields) <= contentIndex || len(fields) <= sourceIndex {
			return nil, fmt.Errorf("worklist row missing fields: %q", line)
		}
		if fields[sourceIndex] == "" {
			continue
		}
		rows = append(rows, precisionQueueCandidate{
			ContentPath: fields[contentIndex],
			SourcePDF:   fields[sourceIndex],
			Reason:      "stage1_audit_retypeset",
		})
	}
	return rows, nil
}

func readPrecisionSourceByPath(path string) (map[string]string, error) {
	rows, err := readWorklistPrecisionRows(path)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, row := range rows {
		if row.ContentPath != "" && row.SourcePDF != "" {
			out[row.ContentPath] = row.SourcePDF
		}
	}
	return out, nil
}

func readPrecisionLines(path string) ([]string, error) {
	if path == "" {
		return nil, nil
	}
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	lines := []string{}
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

type precisionQueueEventOptions struct {
	EventPath    string
	WorklistPath string
	ActivePath   string
	PassedPath   string
	FreshPath    string
	BlockedPath  string
	RiskPath     string
}

type precisionQueueEvent struct {
	Kind      string
	AgentID   string
	Path      string
	SourcePDF string
	Reason    string
	FilePath  string
}

func applyPrecisionQueueEvents(opts precisionQueueEventOptions) error {
	events, err := readPrecisionQueueEvents(opts.EventPath)
	if err != nil {
		return err
	}
	if len(events) == 0 {
		return nil
	}
	active, err := readActivePrecisionRows(opts.ActivePath)
	if err != nil {
		return err
	}
	passedLines, err := readPrecisionLines(opts.PassedPath)
	if err != nil {
		return err
	}
	fresh, err := readFreshPrecisionRows(opts.FreshPath)
	if err != nil {
		return err
	}
	blockedLines, err := readPrecisionLines(opts.BlockedPath)
	if err != nil {
		return err
	}
	riskLines, err := readPrecisionLines(opts.RiskPath)
	if err != nil {
		return err
	}
	sourceByPath, err := readPrecisionSourceByPath(opts.WorklistPath)
	if err != nil {
		return err
	}

	for _, event := range events {
		switch event.Kind {
		case "close":
			active = closePrecisionAgent(active, event.AgentID)
		case "activate":
			active = closePrecisionPath(active, event.Path)
			active = append(active, activePrecisionRow{id: event.AgentID, path: event.Path})
			fresh = removeFreshPrecisionPath(fresh, event.Path)
			passedLines = removePrecisionLinesByPath(passedLines, event.Path)
			blockedLines = removePrecisionLinesByPath(blockedLines, event.Path)
		case "fresh":
			if event.SourcePDF == "" {
				event.SourcePDF = sourceByPath[event.Path]
			}
			if event.SourcePDF == "" {
				exists, statErr := precisionPathExists(event.Path)
				if statErr != nil {
					return fmt.Errorf("stat fresh event path %s: %w", event.Path, statErr)
				}
				if !exists {
					active = closePrecisionPath(active, event.Path)
					passedLines = removePrecisionLinesByPath(passedLines, event.Path)
					blockedLines = removePrecisionLinesByPath(blockedLines, event.Path)
					fresh = removeFreshPrecisionPath(fresh, event.Path)
					riskLines = removePrecisionLinesByPath(riskLines, event.Path)
					continue
				}
				return fmt.Errorf("fresh event missing source_pdf and worklist has no source: %s", event.Path)
			}
			active = closePrecisionPath(active, event.Path)
			passedLines = removePrecisionLinesByPath(passedLines, event.Path)
			blockedLines = removePrecisionLinesByPath(blockedLines, event.Path)
			fresh = upsertFreshPrecisionPath(fresh, precisionQueueCandidate{ContentPath: event.Path, SourcePDF: event.SourcePDF, Reason: event.Reason})
		case "fresh-file":
			paths, err := readPrecisionEventPathFile(event.FilePath)
			if err != nil {
				return err
			}
			for _, path := range paths {
				fresh = removeFreshPrecisionPathByReason(fresh, path, event.Reason)
			}
		case "fresh-remove":
			fresh = removeFreshPrecisionPath(fresh, event.Path)
		case "pass":
			active = closePrecisionPath(active, event.Path)
			passedLines = removePrecisionLinesByPath(passedLines, event.Path)
			passedLines = appendUniquePrecisionLine(passedLines, event.Path+"\t"+event.Reason)
			fresh = removeFreshPrecisionPath(fresh, event.Path)
			riskLines = removePrecisionLinesByPath(riskLines, event.Path)
		case "risk":
			riskLines = appendUniquePrecisionLine(riskLines, event.Path+"\t"+event.Reason)
		case "risk-clear":
			riskLines = removePrecisionLinesByPath(riskLines, event.Path)
		case "block-clear":
			blockedLines = removePrecisionLinesByPath(blockedLines, event.Path)
		case "block", "errored":
			active = closePrecisionPath(active, event.Path)
			passedLines = removePrecisionLinesByPath(passedLines, event.Path)
			fresh = removeFreshPrecisionPath(fresh, event.Path)
			if event.Kind == "block" {
				blockedLines = appendUniquePrecisionLine(blockedLines, event.Path+"\t"+event.Reason)
			}
		default:
			return fmt.Errorf("unknown precision queue event kind: %s", event.Kind)
		}
	}

	if err := writeActivePrecisionRows(opts.ActivePath, active); err != nil {
		return err
	}
	if err := writePrecisionLines(opts.PassedPath, passedLines); err != nil {
		return err
	}
	if err := writeFreshPrecisionRows(opts.FreshPath, fresh); err != nil {
		return err
	}
	if opts.BlockedPath != "" {
		if err := writePrecisionLines(opts.BlockedPath, blockedLines); err != nil {
			return err
		}
	}
	if opts.RiskPath != "" {
		if err := writePrecisionLines(opts.RiskPath, riskLines); err != nil {
			return err
		}
	}
	return nil
}

func readPrecisionQueueEvents(path string) ([]precisionQueueEvent, error) {
	lines, err := readPrecisionLines(path)
	if err != nil {
		return nil, err
	}
	events := []precisionQueueEvent{}
	for _, line := range lines {
		fields := strings.Split(line, "\t")
		if len(fields) == 0 {
			continue
		}
		event := precisionQueueEvent{Kind: fields[0]}
		if event.Kind == "blocked" {
			event.Kind = "block"
		}
		switch event.Kind {
		case "close":
			if len(fields) == 2 {
				event.AgentID = fields[1]
			} else if len(fields) == 3 {
				event.Path = fields[1]
				event.AgentID = fields[2]
			} else {
				return nil, fmt.Errorf("close event needs 2 or 3 fields: %q", line)
			}
		case "activate":
			if len(fields) != 3 {
				return nil, fmt.Errorf("activate event needs 3 fields: %q", line)
			}
			event.AgentID = fields[1]
			event.Path = fields[2]
		case "fresh":
			if len(fields) != 3 && len(fields) != 4 {
				return nil, fmt.Errorf("fresh event needs 3 or 4 fields: %q", line)
			}
			event.Path = fields[1]
			if len(fields) == 3 {
				event.Reason = fields[2]
			} else {
				event.SourcePDF = fields[2]
				event.Reason = fields[3]
			}
		case "fresh-file":
			if len(fields) != 3 {
				return nil, fmt.Errorf("fresh-file event needs 3 fields: %q", line)
			}
			event.FilePath = fields[1]
			event.Reason = fields[2]
		case "fresh-remove":
			if len(fields) != 2 {
				return nil, fmt.Errorf("fresh-remove event needs 2 fields: %q", line)
			}
			event.Path = fields[1]
		case "pass", "risk", "block", "errored", "risk-clear", "block-clear":
			if len(fields) != 3 {
				return nil, fmt.Errorf("%s event needs 3 fields: %q", event.Kind, line)
			}
			event.Path = fields[1]
			event.Reason = fields[2]
		default:
			return nil, fmt.Errorf("unknown precision queue event kind: %s", event.Kind)
		}
		events = append(events, event)
	}
	return events, nil
}

func readPrecisionEventPathFile(path string) ([]string, error) {
	lines, err := readPrecisionLines(path)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	paths := []string{}
	for _, line := range lines {
		fields := strings.Split(line, "\t")
		if len(fields) == 0 {
			continue
		}
		contentPath := fields[0]
		if !strings.HasPrefix(contentPath, "content/") || seen[contentPath] {
			continue
		}
		seen[contentPath] = true
		paths = append(paths, contentPath)
	}
	sort.Strings(paths)
	return paths, nil
}

func precisionPathExists(path string) (bool, error) {
	if path == "" {
		return false, nil
	}
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func closePrecisionAgent(rows []activePrecisionRow, agentID string) []activePrecisionRow {
	out := rows[:0]
	for _, row := range rows {
		if row.id != agentID {
			out = append(out, row)
		}
	}
	return out
}

func closePrecisionPath(rows []activePrecisionRow, path string) []activePrecisionRow {
	out := rows[:0]
	for _, row := range rows {
		if row.path != path {
			out = append(out, row)
		}
	}
	return out
}

func removeFreshPrecisionPath(rows []precisionQueueCandidate, path string) []precisionQueueCandidate {
	out := rows[:0]
	for _, row := range rows {
		if row.ContentPath != path {
			out = append(out, row)
		}
	}
	return out
}

func removeFreshPrecisionPathByReason(rows []precisionQueueCandidate, path string, reason string) []precisionQueueCandidate {
	out := rows[:0]
	for _, row := range rows {
		if row.ContentPath != path || row.Reason != reason {
			out = append(out, row)
		}
	}
	return out
}

func upsertFreshPrecisionPath(rows []precisionQueueCandidate, candidate precisionQueueCandidate) []precisionQueueCandidate {
	for i, row := range rows {
		if row.ContentPath == candidate.ContentPath {
			rows[i] = candidate
			return rows
		}
	}
	return append(rows, candidate)
}

func appendUniquePrecisionLine(lines []string, line string) []string {
	for _, existing := range lines {
		if existing == line {
			return lines
		}
	}
	return append(lines, line)
}

func precisionLinesContainPath(lines []string, path string) bool {
	for _, line := range lines {
		fields := strings.Split(line, "\t")
		if len(fields) > 0 && fields[0] == path {
			return true
		}
	}
	return false
}

func removePrecisionLinesByPath(lines []string, path string) []string {
	out := lines[:0]
	for _, line := range lines {
		fields := strings.Split(line, "\t")
		if len(fields) > 0 && fields[0] == path {
			continue
		}
		out = append(out, line)
	}
	return out
}

func writeActivePrecisionRows(path string, rows []activePrecisionRow) error {
	lines := make([]string, 0, len(rows))
	seenIDs := map[string]bool{}
	seenPaths := map[string]bool{}
	for _, row := range rows {
		if row.id == "" || row.path == "" || seenIDs[row.id] || seenPaths[row.path] {
			continue
		}
		seenIDs[row.id] = true
		seenPaths[row.path] = true
		lines = append(lines, row.id+"\t"+row.path)
	}
	return writePrecisionLines(path, lines)
}

func writeFreshPrecisionRows(path string, rows []precisionQueueCandidate) error {
	lines := make([]string, 0, len(rows))
	seen := map[string]bool{}
	for _, row := range rows {
		if row.ContentPath == "" || seen[row.ContentPath] {
			continue
		}
		seen[row.ContentPath] = true
		lines = append(lines, row.ContentPath+"\t"+row.SourcePDF+"\t"+row.Reason)
	}
	return writePrecisionLines(path, lines)
}

func buildPrecisionManifestRows(workRows []precisionQueueCandidate, freshRows []precisionQueueCandidate, activeRows []activePrecisionRow, passed map[string]string, blocked map[string]string, risks map[string]string) []precisionManifestRow {
	sourceByPath := map[string]string{}
	order := []string{}
	addPath := func(path string) {
		if path == "" {
			return
		}
		if _, ok := sourceByPath[path]; !ok {
			order = append(order, path)
		}
	}
	for _, row := range workRows {
		addPath(row.ContentPath)
		sourceByPath[row.ContentPath] = row.SourcePDF
	}
	freshByPath := map[string]precisionQueueCandidate{}
	for _, row := range freshRows {
		addPath(row.ContentPath)
		freshByPath[row.ContentPath] = row
		if sourceByPath[row.ContentPath] == "" {
			sourceByPath[row.ContentPath] = row.SourcePDF
		}
	}
	activeByPath := map[string]string{}
	for _, row := range activeRows {
		addPath(row.path)
		activeByPath[row.path] = row.id
	}
	for _, path := range sortedPrecisionMapKeys(passed) {
		addPath(path)
	}
	for _, path := range sortedPrecisionMapKeys(blocked) {
		addPath(path)
	}
	for _, path := range sortedPrecisionMapKeys(risks) {
		addPath(path)
	}

	rows := make([]precisionManifestRow, 0, len(order))
	for _, path := range order {
		status := "unprocessed"
		reason := "stage1_audit_retypeset"
		agentID := ""
		if row, ok := freshByPath[path]; ok {
			status = "processing"
			reason = row.Reason
			if sourceByPath[path] == "" {
				sourceByPath[path] = row.SourcePDF
			}
		}
		if passReason, ok := passed[path]; ok {
			status = "completed"
			reason = passReason
		}
		if blockReason, ok := blocked[path]; ok {
			status = "unprocessed"
			reason = blockReason
		}
		if riskReason, ok := risks[path]; ok {
			status = "unprocessed"
			reason = riskReason
			agentID = ""
		}
		if id, ok := activeByPath[path]; ok {
			status = "processing"
			agentID = id
		}
		rows = append(rows, precisionManifestRow{
			ContentPath: path,
			SourcePDF:   sourceByPath[path],
			Status:      status,
			Reason:      reason,
			AgentID:     agentID,
		})
	}
	return rows
}

func sortedPrecisionMapKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func writePrecisionManifest(path string, rows []precisionManifestRow) error {
	lines := []string{"content_path\tsource_pdf\tstatus\treason\tagent_id"}
	for _, row := range rows {
		if row.ContentPath == "" {
			continue
		}
		lines = append(lines, strings.Join([]string{
			row.ContentPath,
			row.SourcePDF,
			row.Status,
			row.Reason,
			precisionManifestField(row.AgentID),
		}, "\t"))
	}
	return writePrecisionLines(path, lines)
}

func precisionManifestField(value string) string {
	if value == "" {
		return "-"
	}
	return value
}

func writePrecisionLines(path string, lines []string) error {
	var b strings.Builder
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return os.WriteFile(path, []byte(b.String()), 0644)
}
