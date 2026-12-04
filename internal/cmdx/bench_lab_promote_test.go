// Thin deterministic tests for BenchLabPromoteCheckCmd: the T4
// promotion gate over fabricated lab evidence. Portable: t.TempDir +
// WriteLabEvidence with armed LabResults only, no hosts, no shell, no
// network. Every refusal and verdict path is pinned through the
// public command, never through internal storage.
package cmdx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"regulus-ai/internal/bench"
)

// promoteResult arms one fabricated LabResult for the given agent and
// stored verdict word (bench.LabPass or "succeeded").
func promoteResult(agent, task, verdict string) bench.LabResult {
	return bench.LabResult{
		AgentID: agent, TaskID: task, Split: "holdout",
		RunID: "r-" + agent + "-" + task, AgentExecutionID: "a-" + agent,
		SessionID: "s", Verdict: verdict, TraceHint: "hint",
		Outcome: bench.AgentOutcome{TaskID: task, Split: "holdout", Status: verdict},
	}
}

// writePromoteEvidence fabricates one valid per-task lab evidence dir
// <parent>/<task> holding exactly the armed results.
func writePromoteEvidence(t *testing.T, parent, task string, results []bench.LabResult) {
	t.Helper()
	if len(results) == 0 {
		t.Fatal("writePromoteEvidence needs at least one result")
	}
	for i := range results {
		results[i].TaskID = task
		if results[i].Outcome.TaskID == "" {
			results[i].Outcome.TaskID = task
		}
	}
	cfg := bench.LabConfig{Mode: bench.LabModeSingle, Agent: results[0].AgentID, Task: task, Seed: 7}
	if _, err := bench.WriteLabEvidence(filepath.Join(parent, task), cfg, results, "head", "2026-01-01T00:00:00Z"); err != nil {
		t.Fatalf("write evidence for %s: %v", task, err)
	}
}

func promoteArgs(parent string, extra ...string) []string {
	base := []string{"--evidence-parent", parent, "--holdout-tasks", "H1,H2", "--agents", "baseline"}
	return append(base, extra...)
}

func TestBenchLabPromoteParseFail(t *testing.T) {
	dir := t.TempDir()
	parent := filepath.Join(dir, "ev")
	if err := os.MkdirAll(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	cases := map[string][]string{
		"bad flag":        {"--nope"},
		"positional":      {"--evidence-parent", parent, "--holdout-tasks", "H1", "--agents", "baseline", "extra"},
		"missing parent":  {"--holdout-tasks", "H1", "--agents", "baseline"},
		"empty parent":    {"--evidence-parent", "", "--holdout-tasks", "H1", "--agents", "baseline"},
		"missing holdout": {"--evidence-parent", parent, "--agents", "baseline"},
		"empty holdout":   {"--evidence-parent", parent, "--holdout-tasks", " , ", "--agents", "baseline"},
		"missing agents":  {"--evidence-parent", parent, "--holdout-tasks", "H1"},
		"empty agents":    {"--evidence-parent", parent, "--holdout-tasks", "H1", "--agents", " ,"},
		"negative min":    {"--evidence-parent", parent, "--holdout-tasks", "H1", "--agents", "baseline", "--min-holdout-pass", "-1"},
	}
	for name, args := range cases {
		io, _, errb := labTestIO(dir)
		if code := io.BenchLabPromoteCheckCmd(args); code != 2 {
			t.Fatalf("%s: exit = %d, want 2", name, code)
		}
		if errb.Len() == 0 {
			t.Fatalf("%s: parse failures must explain themselves on stderr", name)
		}
	}
}

func TestBenchLabPromoteMissingParent(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "no-such-parent")
	io, _, errb := labTestIO(dir)
	args := []string{"--evidence-parent", missing, "--holdout-tasks", "H1", "--agents", "baseline"}
	if code := io.BenchLabPromoteCheckCmd(args); code != 1 {
		t.Fatalf("missing parent exit = %d, want 1", code)
	}
	if !strings.Contains(errb.String(), "no-such-parent") {
		t.Fatalf("missing parent must name the dir, got %q", errb.String())
	}
}

func TestBenchLabPromoteEmptyParent(t *testing.T) {
	dir := t.TempDir()
	parent := filepath.Join(dir, "ev")
	if err := os.MkdirAll(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	io, _, errb := labTestIO(dir)
	args := []string{"--evidence-parent", parent, "--holdout-tasks", "H1", "--agents", "baseline"}
	if code := io.BenchLabPromoteCheckCmd(args); code != 1 {
		t.Fatalf("empty parent exit = %d, want 1 (fail closed)", code)
	}
	if errb.Len() == 0 {
		t.Fatal("empty parent must explain itself on stderr")
	}
}

func TestBenchLabPromoteExactThreshold(t *testing.T) {
	dir := t.TempDir()
	parent := filepath.Join(dir, "ev")
	writePromoteEvidence(t, parent, "H1", []bench.LabResult{promoteResult("baseline", "H1", bench.LabPass)})
	writePromoteEvidence(t, parent, "H2", []bench.LabResult{promoteResult("baseline", "H2", "succeeded")})
	io, out, _ := labTestIO(dir)
	args := promoteArgs(parent, "--min-holdout-pass", "2")
	if code := io.BenchLabPromoteCheckCmd(args); code != 0 {
		t.Fatalf("exact threshold exit = %d, want 0", code)
	}
	got := out.String()
	for _, want := range []string{"agent | holdout p/t | exploration p/t", "baseline | 2/2 | 0/0", "PASS"} {
		if !strings.Contains(got, want) {
			t.Fatalf("PASS output must contain %q, got %q", want, got)
		}
	}
}

func TestBenchLabPromoteBelowThreshold(t *testing.T) {
	dir := t.TempDir()
	parent := filepath.Join(dir, "ev")
	writePromoteEvidence(t, parent, "H1", []bench.LabResult{
		promoteResult("baseline", "H1", bench.LabPass),
		promoteResult("anchored", "H1", bench.LabFail),
	})
	writePromoteEvidence(t, parent, "H2", []bench.LabResult{
		promoteResult("baseline", "H2", bench.LabFail),
		promoteResult("anchored", "H2", bench.LabFail),
	})
	io, out, _ := labTestIO(dir)
	args := []string{"--evidence-parent", parent, "--holdout-tasks", "H1,H2", "--agents", "baseline,anchored", "--min-holdout-pass", "2"}
	if code := io.BenchLabPromoteCheckCmd(args); code != 1 {
		t.Fatalf("below threshold exit = %d, want 1", code)
	}
	got := out.String()
	for _, want := range []string{"FAIL", "baseline", "anchored"} {
		if !strings.Contains(got, want) {
			t.Fatalf("FAIL output must contain %q, got %q", want, got)
		}
	}
	if !strings.Contains(got, "baseline | 1/2") || !strings.Contains(got, "anchored | 0/2") {
		t.Fatalf("FAIL table must show per-agent holdout counts, got %q", got)
	}
}

func TestBenchLabPromoteSplitCounts(t *testing.T) {
	dir := t.TempDir()
	parent := filepath.Join(dir, "ev")
	writePromoteEvidence(t, parent, "H1", []bench.LabResult{promoteResult("baseline", "H1", bench.LabPass)})
	writePromoteEvidence(t, parent, "H2", []bench.LabResult{promoteResult("baseline", "H2", bench.LabFail)})
	writePromoteEvidence(t, parent, "E1", []bench.LabResult{promoteResult("baseline", "E1", bench.LabPass)})
	writePromoteEvidence(t, parent, "E2", []bench.LabResult{promoteResult("baseline", "E2", bench.LabFail)})
	io, out, _ := labTestIO(dir)
	// H1,H2 are holdout; E1,E2 are exploration. Exploration passes
	// must not leak into the holdout gate.
	args := []string{"--evidence-parent", parent, "--holdout-tasks", "H1,H2", "--agents", "baseline", "--min-holdout-pass", "1"}
	if code := io.BenchLabPromoteCheckCmd(args); code != 0 {
		t.Fatalf("split counts exit = %d, want 0", code)
	}
	if got := out.String(); !strings.Contains(got, "baseline | 1/2 | 1/2") {
		t.Fatalf("table must split holdout vs exploration as 1/2 | 1/2, got %q", got)
	}
}

func TestBenchLabPromoteOutcomeFallback(t *testing.T) {
	dir := t.TempDir()
	parent := filepath.Join(dir, "ev")
	// Stored shape without a top-level verdict: the pass lives on the
	// outcome status and still counts.
	res := promoteResult("baseline", "H1", "")
	res.Verdict = ""
	res.Outcome.Status = bench.AgentPass
	writePromoteEvidence(t, parent, "H1", []bench.LabResult{res})
	writePromoteEvidence(t, parent, "H2", []bench.LabResult{promoteResult("baseline", "H2", bench.LabFail)})
	io, out, _ := labTestIO(dir)
	args := []string{"--evidence-parent", parent, "--holdout-tasks", "H1,H2", "--agents", "baseline", "--min-holdout-pass", "1"}
	if code := io.BenchLabPromoteCheckCmd(args); code != 0 {
		t.Fatalf("outcome fallback exit = %d, want 0", code)
	}
	if got := out.String(); !strings.Contains(got, "baseline | 1/2") {
		t.Fatalf("outcome-status pass must count, got %q", got)
	}
}

func TestBenchLabPromoteCorruptEvidence(t *testing.T) {
	dir := t.TempDir()
	parent := filepath.Join(dir, "ev")
	writePromoteEvidence(t, parent, "H1", []bench.LabResult{promoteResult("baseline", "H1", bench.LabPass)})
	bad := filepath.Join(parent, "H2")
	if err := os.MkdirAll(bad, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "config.json"), []byte("{junk"), 0o644); err != nil {
		t.Fatal(err)
	}
	io, _, errb := labTestIO(dir)
	args := promoteArgs(parent)
	if code := io.BenchLabPromoteCheckCmd(args); code != 1 {
		t.Fatalf("corrupt evidence exit = %d, want 1", code)
	}
	if !strings.Contains(errb.String(), "H2") {
		t.Fatalf("corrupt evidence must name the task subdir, got %q", errb.String())
	}
}
