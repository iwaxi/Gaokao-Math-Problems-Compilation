package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPlannedRequestTimesStayUnderRPMCap(t *testing.T) {
	cfg := rateLimitConfig{
		Interval:     1700 * time.Millisecond,
		Burst:        2,
		MaxPerMinute: 36,
	}
	times := planRequestTimes(time.Unix(0, 0), 80, cfg)
	if got := maxRequestsInRollingWindow(times, time.Minute); got > 36 {
		t.Fatalf("max requests in rolling minute = %d, want <= 36", got)
	}
}

func TestPlannedRequestTimesAllowConfiguredBurst(t *testing.T) {
	cfg := rateLimitConfig{
		Interval:     1700 * time.Millisecond,
		Burst:        2,
		MaxPerMinute: 36,
	}
	times := planRequestTimes(time.Unix(0, 0), 3, cfg)
	if !times[0].Equal(times[1]) {
		t.Fatalf("first two requests should share the initial burst slot: %v", times)
	}
	if got := times[2].Sub(times[1]); got != cfg.Interval {
		t.Fatalf("third request delay = %s, want %s", got, cfg.Interval)
	}
}

func TestParsePrecisionDraftRejectsBadJSON(t *testing.T) {
	if _, err := parsePrecisionDraft(`{"risk": "low",`); err == nil {
		t.Fatalf("expected invalid JSON to be rejected")
	}
}

func TestParsePrecisionDraftAcceptsOuterMarkdownFence(t *testing.T) {
	raw := "```json\n" +
		`{"risk":"low","revised_tex":"\\begin{problem}\n已知 \\(x=1\\).\n\\end{problem}","notes":[],"questions":[]}` +
		"\n```"
	draft, err := parsePrecisionDraft(raw)
	if err != nil {
		t.Fatalf("parsePrecisionDraft failed: %v", err)
	}
	if draft.Risk != "low" {
		t.Fatalf("risk = %q, want low", draft.Risk)
	}
}

func TestParsePrecisionDraftDowngradesChineseMathrm(t *testing.T) {
	draft, err := parsePrecisionDraft(`{"risk":"low","revised_tex":"\\begin{problem}\n边长为 \\(4\\mathrm{寸}\\).\n\\end{problem}","notes":[],"questions":[]}`)
	if err != nil {
		t.Fatalf("parsePrecisionDraft failed: %v", err)
	}
	if draft.Risk != "high" {
		t.Fatalf("risk = %q, want high for Chinese text inside \\mathrm", draft.Risk)
	}
	if shouldWriteDraft(true, draft) {
		t.Fatalf("Chinese \\mathrm draft must not be auto-written")
	}
}

func TestParsePrecisionDraftDowngradesNestedAnswerOrSolution(t *testing.T) {
	raw := `{"risk":"low","revised_tex":"\\begin{problem}\n已知 \\(x=1\\).\n\\begin{solution}\n解得 \\(x=1\\).\n\\end{solution}\n\\end{problem}","notes":[],"questions":[]}`
	draft, err := parsePrecisionDraft(raw)
	if err != nil {
		t.Fatalf("parsePrecisionDraft failed: %v", err)
	}
	if draft.Risk != "high" {
		t.Fatalf("risk = %q, want high for solution nested in problem", draft.Risk)
	}
	if shouldWriteDraft(true, draft) {
		t.Fatalf("nested solution draft must not be auto-written")
	}
}

func TestParsePrecisionDraftWithSourceDowngradesEnvironmentCountChanges(t *testing.T) {
	original := "\\begin{problem}\n已知 \\(x=1\\).\n\\end{problem}\n\\begin{answer}\n\\(1\\)\n\\end{answer}"
	raw := `{"risk":"low","revised_tex":"\\begin{problem}\n已知 \\(x=1\\).\n\\end{problem}\n\\begin{solution}\n\\(1\\)\n\\end{solution}","notes":[],"questions":[]}`
	draft, err := parsePrecisionDraftWithSource(raw, original)
	if err != nil {
		t.Fatalf("parsePrecisionDraftWithSource failed: %v", err)
	}
	if draft.Risk != "high" {
		t.Fatalf("risk = %q, want high when answer env changes to solution env", draft.Risk)
	}
	if shouldWriteDraft(true, draft) {
		t.Fatalf("environment-count-changing draft must not be auto-written")
	}
}

func TestParsePrecisionDraftWithSourceDowngradesProblemDisplayMath(t *testing.T) {
	original := "\\begin{problem}\n已知 \\(x=1\\)，求 \\(x\\).\n\\end{problem}"
	raw := `{"risk":"low","revised_tex":"\\begin{problem}\n已知\n\\[x=1\\]\n，求 \\(x\\).\n\\end{problem}","notes":[],"questions":[]}`
	draft, err := parsePrecisionDraftWithSource(raw, original)
	if err != nil {
		t.Fatalf("parsePrecisionDraftWithSource failed: %v", err)
	}
	if draft.Risk != "high" {
		t.Fatalf("risk = %q, want high for display math inside problem", draft.Risk)
	}
}

func TestParsePrecisionDraftWithSourceDowngradesNewGraphicsCommands(t *testing.T) {
	original := "\\begin{problem}\n已知 \\(x=1\\).\n\\end{problem}"
	raw := `{"risk":"low","revised_tex":"\\begin{problem}\n已知 \\(x=1\\).\n\\begin{tikzpicture}\\draw (0,0)--(1,0);\\end{tikzpicture}\n\\end{problem}","notes":[],"questions":[]}`
	draft, err := parsePrecisionDraftWithSource(raw, original)
	if err != nil {
		t.Fatalf("parsePrecisionDraftWithSource failed: %v", err)
	}
	if draft.Risk != "high" {
		t.Fatalf("risk = %q, want high for newly added graphics commands", draft.Risk)
	}
}

func TestParsePrecisionDraftDowngradesDocumentWrapperAndLegacyMacros(t *testing.T) {
	raw := `{"risk":"low","revised_tex":"\\documentclass{ctexbook}\n\\begin{document}\n\\begin{problem}\n已知 \\(x=1\\).\n\\end{problem}\n\\answer{\\(1\\)}\n\\end{document}","notes":[],"questions":[]}`
	draft, err := parsePrecisionDraft(raw)
	if err != nil {
		t.Fatalf("parsePrecisionDraft failed: %v", err)
	}
	if draft.Risk != "high" {
		t.Fatalf("risk = %q, want high for document wrappers and legacy answer macros", draft.Risk)
	}
}

func TestParsePrecisionDraftAllowsChineseTextUnit(t *testing.T) {
	draft, err := parsePrecisionDraft(`{"risk":"low","revised_tex":"\\begin{problem}\n边长为 \\(4\\text{寸}\\).\n\\end{problem}","notes":[],"questions":[]}`)
	if err != nil {
		t.Fatalf("parsePrecisionDraft failed: %v", err)
	}
	if draft.Risk != "low" {
		t.Fatalf("risk = %q, want low for Chinese unit in \\text", draft.Risk)
	}
}

func TestShouldWriteDraftOnlyAllowsLowRiskWithFlag(t *testing.T) {
	if shouldWriteDraft(false, precisionDraft{Risk: "low"}) {
		t.Fatalf("dry-run must not write low-risk drafts")
	}
	if shouldWriteDraft(true, precisionDraft{Risk: "medium"}) {
		t.Fatalf("medium risk draft must not be written")
	}
	if !shouldWriteDraft(true, precisionDraft{Risk: "low"}) {
		t.Fatalf("low-risk draft should be writable only when write flag is set")
	}
}

func TestRunPrecisionBatchUsesCache(t *testing.T) {
	dir := t.TempDir()
	texPath := filepath.Join(dir, "paper.tex")
	if err := os.WriteFile(texPath, []byte("\\begin{problem}\n已知 x=1.\n\\end{problem}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cacheDir := filepath.Join(dir, "cache")
	mock := &countingPrecisionClient{response: `{"risk":"low","revised_tex":"\\begin{problem}\n已知 \\(x=1\\).\n\\end{problem}\n","notes":["wrap x"],"questions":[]}`}
	opts := precisionBatchOptions{
		TexPaths:              []string{texPath},
		Model:                 "z-ai/glm-5.1",
		PromptTemplate:        "RULES\n{{SCAN_HITS}}\n{{TEX_FRAGMENT}}",
		CacheDir:              cacheDir,
		OutputPath:            filepath.Join(dir, "drafts.jsonl"),
		DiffPath:              filepath.Join(dir, "drafts.diff"),
		LogPath:               filepath.Join(dir, "requests.jsonl"),
		Limit:                 1,
		Rate:                  defaultRateLimitConfig(),
		Client:                mock,
		DryRun:                true,
		WriteLowRisk:          false,
		RequestTimeout:        time.Second,
		MaxConsecutiveErrors:  3,
		AllowHighRiskRequests: true,
	}

	if err := runPrecisionBatch(context.Background(), opts); err != nil {
		t.Fatalf("first runPrecisionBatch failed: %v", err)
	}
	if err := runPrecisionBatch(context.Background(), opts); err != nil {
		t.Fatalf("second runPrecisionBatch failed: %v", err)
	}
	if mock.calls != 1 {
		t.Fatalf("client calls = %d, want 1 because second run should hit cache", mock.calls)
	}
}

func TestRunPrecisionBatchBatchesMultipleBlocksPerRequest(t *testing.T) {
	dir := t.TempDir()
	texPath := filepath.Join(dir, "paper.tex")
	tex := strings.Join([]string{
		"\\begin{problem}\n已知 x=1.\n\\end{problem}",
		"\\begin{problem}\n已知 y=2.\n\\end{problem}",
		"\\begin{problem}\n已知 z=3.\n\\end{problem}",
	}, "\n\n")
	if err := os.WriteFile(texPath, []byte(tex), 0644); err != nil {
		t.Fatal(err)
	}
	mock := &countingPrecisionClient{response: `[
{"block_index":1,"risk":"low","revised_tex":"\\begin{problem}\n已知 \\(x=1\\).\n\\end{problem}","notes":["wrap x"],"questions":[]},
{"block_index":2,"risk":"low","revised_tex":"\\begin{problem}\n已知 \\(y=2\\).\n\\end{problem}","notes":["wrap y"],"questions":[]},
{"block_index":3,"risk":"low","revised_tex":"\\begin{problem}\n已知 \\(z=3\\).\n\\end{problem}","notes":["wrap z"],"questions":[]}
]`}
	outPath := filepath.Join(dir, "drafts.jsonl")
	opts := precisionBatchOptions{
		TexPaths:             []string{texPath},
		Model:                "z-ai/glm-5.1",
		PromptTemplate:       "RULES\n{{SCAN_HITS}}\n{{TEX_FRAGMENT}}",
		CacheDir:             filepath.Join(dir, "cache"),
		OutputPath:           outPath,
		DiffPath:             filepath.Join(dir, "drafts.diff"),
		LogPath:              filepath.Join(dir, "requests.jsonl"),
		Limit:                3,
		BlocksPerRequest:     3,
		Rate:                 defaultRateLimitConfig(),
		Client:               mock,
		DryRun:               true,
		RequestTimeout:       time.Second,
		MaxConsecutiveErrors: 3,
	}

	if err := runPrecisionBatch(context.Background(), opts); err != nil {
		t.Fatalf("runPrecisionBatch failed: %v", err)
	}
	if mock.calls != 1 {
		t.Fatalf("client calls = %d, want 1 batched request", mock.calls)
	}
	if got := readResultPaths(t, outPath); len(got) != 3 {
		t.Fatalf("result rows = %d, want 3", len(got))
	}
}

func TestRunPrecisionBatchForcesSequentialOutputOrder(t *testing.T) {
	dir := t.TempDir()
	oldPath := filepath.Join(dir, "1952.tex")
	newPath := filepath.Join(dir, "1953.tex")
	for _, path := range []string{oldPath, newPath} {
		if err := os.WriteFile(path, []byte("\\begin{problem}\n已知 x=1.\n\\end{problem}\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	outPath := filepath.Join(dir, "drafts.jsonl")
	mock := &countingPrecisionClient{response: `{"risk":"low","revised_tex":"\\begin{problem}\n已知 \\(x=1\\).\n\\end{problem}\n","notes":["wrap x"],"questions":[]}`}
	opts := precisionBatchOptions{
		TexPaths:             []string{oldPath, newPath},
		Model:                "z-ai/glm-5.1",
		PromptTemplate:       "{{TEX_FRAGMENT}}",
		CacheDir:             filepath.Join(dir, "cache"),
		OutputPath:           outPath,
		DiffPath:             filepath.Join(dir, "drafts.diff"),
		LogPath:              filepath.Join(dir, "requests.jsonl"),
		Limit:                2,
		Concurrency:          2,
		Rate:                 defaultRateLimitConfig(),
		Client:               mock,
		DryRun:               true,
		RequestTimeout:       time.Second,
		MaxConsecutiveErrors: 3,
	}

	if err := runPrecisionBatch(context.Background(), opts); err != nil {
		t.Fatalf("runPrecisionBatch failed: %v", err)
	}
	got := readResultPaths(t, outPath)
	want := []string{filepath.ToSlash(oldPath), filepath.ToSlash(newPath)}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("result order = %v, want %v", got, want)
	}
}

func TestRunPrecisionBatchAllowsTwoConcurrentRequests(t *testing.T) {
	dir := t.TempDir()
	firstPath := filepath.Join(dir, "1952.tex")
	secondPath := filepath.Join(dir, "1953.tex")
	for _, path := range []string{firstPath, secondPath} {
		if err := os.WriteFile(path, []byte("\\begin{problem}\n已知 x=1.\n\\end{problem}\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	mock := &concurrencyPrecisionClient{
		response: `{"risk":"low","revised_tex":"\\begin{problem}\n已知 \\(x=1\\).\n\\end{problem}\n","notes":["wrap x"],"questions":[]}`,
		delay:    50 * time.Millisecond,
	}
	opts := precisionBatchOptions{
		TexPaths:             []string{firstPath, secondPath},
		Model:                "z-ai/glm-5.1",
		PromptTemplate:       "{{TEX_FRAGMENT}}",
		CacheDir:             filepath.Join(dir, "cache"),
		OutputPath:           filepath.Join(dir, "drafts.jsonl"),
		DiffPath:             filepath.Join(dir, "drafts.diff"),
		LogPath:              filepath.Join(dir, "requests.jsonl"),
		Limit:                2,
		Concurrency:          2,
		Rate:                 rateLimitConfig{Interval: time.Nanosecond, Burst: 2, MaxPerMinute: 100},
		Client:               mock,
		DryRun:               true,
		RequestTimeout:       time.Second,
		MaxConsecutiveErrors: 3,
	}

	if err := runPrecisionBatch(context.Background(), opts); err != nil {
		t.Fatalf("runPrecisionBatch failed: %v", err)
	}
	if mock.maxInFlight < 2 {
		t.Fatalf("max concurrent requests = %d, want at least 2", mock.maxInFlight)
	}
}

func TestRunPrecisionBatchRetriesTransientFailures(t *testing.T) {
	dir := t.TempDir()
	texPath := filepath.Join(dir, "paper.tex")
	if err := os.WriteFile(texPath, []byte("\\begin{problem}\n已知 x=1.\n\\end{problem}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	mock := &flakyPrecisionClient{
		failuresBeforeSuccess: 1,
		response:              `{"risk":"low","revised_tex":"\\begin{problem}\n已知 \\(x=1\\).\n\\end{problem}\n","notes":["wrap x"],"questions":[]}`,
	}
	opts := precisionBatchOptions{
		TexPaths:             []string{texPath},
		Model:                "z-ai/glm-5.1",
		PromptTemplate:       "{{TEX_FRAGMENT}}",
		CacheDir:             filepath.Join(dir, "cache"),
		OutputPath:           filepath.Join(dir, "drafts.jsonl"),
		DiffPath:             filepath.Join(dir, "drafts.diff"),
		LogPath:              filepath.Join(dir, "requests.jsonl"),
		Limit:                1,
		Concurrency:          2,
		Rate:                 rateLimitConfig{Interval: time.Nanosecond, Burst: 2, MaxPerMinute: 100},
		Client:               mock,
		DryRun:               true,
		RequestTimeout:       time.Second,
		MaxConsecutiveErrors: 3,
		RetryBaseDelay:       time.Nanosecond,
		MaxRequestAttempts:   3,
	}

	if err := runPrecisionBatch(context.Background(), opts); err != nil {
		t.Fatalf("runPrecisionBatch failed: %v", err)
	}
	if mock.calls != 2 {
		t.Fatalf("client calls = %d, want 2 after one retry", mock.calls)
	}
}

func TestBuildPrecisionTasksCanSkipFilesWithoutScanHits(t *testing.T) {
	dir := t.TempDir()
	cleanPath := filepath.Join(dir, "clean.tex")
	dirtyPath := filepath.Join(dir, "dirty.tex")
	for _, path := range []string{cleanPath, dirtyPath} {
		if err := os.WriteFile(path, []byte("\\begin{problem}\n已知 x=1.\n\\end{problem}\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	scanHits := map[string][]string{
		normalizePrecisionPath(dirtyPath): {"dirty.tex:2 [problem/naked_latin_math] 已知 x=1."},
	}
	tasks, err := buildPrecisionTasks([]string{cleanPath, dirtyPath}, scanHits, 10, true)
	if err != nil {
		t.Fatalf("buildPrecisionTasks failed: %v", err)
	}
	if len(tasks) != 1 {
		t.Fatalf("tasks = %d, want 1", len(tasks))
	}
	if tasks[0].Path != filepath.ToSlash(dirtyPath) {
		t.Fatalf("task path = %q, want %q", tasks[0].Path, filepath.ToSlash(dirtyPath))
	}
}

func TestBuildPrecisionTasksIncludesCleanFilesWhenRequested(t *testing.T) {
	dir := t.TempDir()
	cleanPath := filepath.Join(dir, "clean.tex")
	if err := os.WriteFile(cleanPath, []byte("\\begin{problem}\n已知 x=1.\n\\end{problem}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	tasks, err := buildPrecisionTasks([]string{cleanPath}, nil, 10, false)
	if err != nil {
		t.Fatalf("buildPrecisionTasks failed: %v", err)
	}
	if len(tasks) != 1 {
		t.Fatalf("tasks = %d, want 1", len(tasks))
	}
}

func readResultPaths(t *testing.T, path string) []string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var paths []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		var row struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &row); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, row.Path)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	return paths
}

type countingPrecisionClient struct {
	response string
	calls    int
}

func (c *countingPrecisionClient) Complete(ctx context.Context, model string, prompt string) (string, error) {
	c.calls++
	return c.response, nil
}

type concurrencyPrecisionClient struct {
	mu          sync.Mutex
	response    string
	delay       time.Duration
	inFlight    int
	maxInFlight int
}

func (c *concurrencyPrecisionClient) Complete(ctx context.Context, model string, prompt string) (string, error) {
	c.mu.Lock()
	c.inFlight++
	if c.inFlight > c.maxInFlight {
		c.maxInFlight = c.inFlight
	}
	c.mu.Unlock()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(c.delay):
	}
	c.mu.Lock()
	c.inFlight--
	c.mu.Unlock()
	return c.response, nil
}

type flakyPrecisionClient struct {
	response              string
	failuresBeforeSuccess int
	calls                 int
}

func (c *flakyPrecisionClient) Complete(ctx context.Context, model string, prompt string) (string, error) {
	c.calls++
	if c.calls <= c.failuresBeforeSuccess {
		return "", errors.New("temporary nvidia failure")
	}
	return c.response, nil
}
