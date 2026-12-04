// Thin deterministic tests for `bench lab --resume`: a matching evidence
// dir with evaluable results must skip execution without touching a host;
// mismatched or inconclusive evidence must rerun. Portable: t.TempDir +
// fakes only, no heavy lab, no shell, no network.
package cmdx

import (
	"context"
	"strings"
	"testing"

	"regulus-ai/internal/bench"
)

func seedCompareEvidence(t *testing.T, io IO, dir string, results []bench.LabResult, extra ...string) bench.LabComparison {
	t.Helper()
	cmp := bench.LabComparison{
		TaskID: "AT1", Split: "exploration",
		Results: results, Evaluable: 2, Winner: "baseline", Reason: "best rank",
	}
	stubLabCompareOK(t, cmp, nil)
	args := append([]string{"--agents", "baseline,anchored", "--task", "AT1", "--evidence-dir", dir}, extra...)
	if code := io.BenchLabCompareCmd(args); code != 0 {
		t.Fatalf("seed exit = %d, want 0", code)
	}
	return cmp
}

func TestBenchLabCompareResumeSkipsMatchingEvaluable(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	ev := dir + "/ev"
	io, _, _ := labTestIO(dir)
	seedCompareEvidence(t, io, ev, []bench.LabResult{
		cmpResult("baseline", bench.LabPass), cmpResult("anchored", bench.LabFail),
	})
	oldCmp := benchLabCompareFunc
	benchLabCompareFunc = func(context.Context, []bench.LabContestant, bench.AgentTask, string, bench.LabConfig, string) (bench.LabComparison, error) {
		t.Fatal("resume must not execute when matching evaluable evidence exists")
		return bench.LabComparison{}, nil
	}
	defer func() { benchLabCompareFunc = oldCmp }()
	io2, out2, _ := labTestIO(dir)
	args := []string{"--agents", "baseline,anchored", "--task", "AT1", "--evidence-dir", ev, "--resume"}
	if code := io2.BenchLabCompareCmd(args); code != 0 {
		t.Fatalf("resume skip exit = %d, want 0", code)
	}
	got := out2.String()
	for _, want := range []string{"skipped (resume)", "agent-lab "} {
		if !strings.Contains(got, want) {
			t.Fatalf("resume skip must print %q, got %q", want, got)
		}
	}
	if strings.Contains(got, "evidence recorded in") {
		t.Fatalf("resume skip must not rewrite evidence, got %q", got)
	}
}

func TestBenchLabCompareResumeRetriesInconclusive(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	ev := dir + "/ev"
	io, _, _ := labTestIO(dir)
	seedCompareEvidence(t, io, ev, []bench.LabResult{
		cmpResult("baseline", bench.LabTimeout), cmpResult("anchored", bench.LabInfraError),
	})
	called := false
	oldCmp := benchLabCompareFunc
	benchLabCompareFunc = func(context.Context, []bench.LabContestant, bench.AgentTask, string, bench.LabConfig, string) (bench.LabComparison, error) {
		called = true
		return bench.LabComparison{
			TaskID: "AT1", Split: "exploration",
			Results:   []bench.LabResult{cmpResult("baseline", bench.LabPass), cmpResult("anchored", bench.LabFail)},
			Evaluable: 2, Winner: "baseline", Reason: "best rank",
		}, nil
	}
	defer func() { benchLabCompareFunc = oldCmp }()
	io2, _, _ := labTestIO(dir)
	args := []string{"--agents", "baseline,anchored", "--task", "AT1", "--evidence-dir", ev, "--resume"}
	if code := io2.BenchLabCompareCmd(args); code != 0 {
		t.Fatalf("resume retry exit = %d, want 0", code)
	}
	if !called {
		t.Fatal("resume must rerun inconclusive evidence instead of skipping it")
	}
}

func TestBenchLabCompareResumeMismatchReruns(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	ev := dir + "/ev"
	io, _, _ := labTestIO(dir)
	seedCompareEvidence(t, io, ev, []bench.LabResult{
		cmpResult("baseline", bench.LabPass), cmpResult("anchored", bench.LabFail),
	})
	called := false
	oldCmp := benchLabCompareFunc
	benchLabCompareFunc = func(context.Context, []bench.LabContestant, bench.AgentTask, string, bench.LabConfig, string) (bench.LabComparison, error) {
		called = true
		return bench.LabComparison{
			TaskID: "AT1", Split: "exploration",
			Results:   []bench.LabResult{cmpResult("baseline", bench.LabPass), cmpResult("anchored", bench.LabFail)},
			Evaluable: 2, Winner: "baseline", Reason: "best rank",
		}, nil
	}
	defer func() { benchLabCompareFunc = oldCmp }()
	io2, _, _ := labTestIO(dir)
	args := []string{"--agents", "baseline,anchored", "--task", "AT1", "--evidence-dir", ev, "--resume", "--model", "other-model"}
	if code := io2.BenchLabCompareCmd(args); code != 0 {
		t.Fatalf("resume mismatch exit = %d, want 0", code)
	}
	if !called {
		t.Fatal("resume must rerun when the stored config does not match")
	}
}

func TestBenchLabCompareResumeWithoutDirRuns(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	called := false
	oldCmp := benchLabCompareFunc
	benchLabCompareFunc = func(context.Context, []bench.LabContestant, bench.AgentTask, string, bench.LabConfig, string) (bench.LabComparison, error) {
		called = true
		return bench.LabComparison{
			TaskID: "AT1", Split: "exploration",
			Results:   []bench.LabResult{cmpResult("baseline", bench.LabPass), cmpResult("anchored", bench.LabFail)},
			Evaluable: 2, Winner: "baseline", Reason: "best rank",
		}, nil
	}
	defer func() { benchLabCompareFunc = oldCmp }()
	oldResolve, oldProbe := benchLabResolveRunner, benchLabProbeFunc
	benchLabResolveRunner = func(host string) (bench.HeadlessAgent, string, int, bool) {
		return stubLabRunner{}, "", 0, true
	}
	benchLabProbeFunc = func() string { return "pv" }
	defer func() { benchLabResolveRunner, benchLabProbeFunc = oldResolve, oldProbe }()
	io, _, _ := labTestIO(dir)
	args := []string{"--agents", "baseline,anchored", "--task", "AT1", "--resume"}
	if code := io.BenchLabCompareCmd(args); code != 0 {
		t.Fatalf("resume without dir exit = %d, want 0", code)
	}
	if !called {
		t.Fatal("resume without an evidence dir must run normally")
	}
}

func TestBenchLabRunResumeSkipsPass(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	ev := dir + "/ev"
	stubLabRunOK(t, passLabResult())
	io, _, _ := labTestIO(dir)
	args := []string{"--agent", "baseline", "--task", "AT1", "--evidence-dir", ev}
	if code := io.BenchLabRunCmd(bench.LabModeSingle, args); code != 0 {
		t.Fatalf("seed exit = %d, want 0", code)
	}
	oldRun := benchLabRunFunc
	benchLabRunFunc = func(context.Context, bench.HeadlessAgent, bench.LabAgent, bench.AgentTask, string, bench.LabConfig, string) bench.LabResult {
		t.Fatal("resume must not execute when a matching pass exists")
		return bench.LabResult{}
	}
	defer func() { benchLabRunFunc = oldRun }()
	io2, out2, _ := labTestIO(dir)
	args = []string{"--agent", "baseline", "--task", "AT1", "--evidence-dir", ev, "--resume"}
	if code := io2.BenchLabRunCmd(bench.LabModeSingle, args); code != 0 {
		t.Fatalf("resume skip exit = %d, want 0", code)
	}
	if !strings.Contains(out2.String(), "skipped (resume)") {
		t.Fatalf("resume skip must print the skip line, got %q", out2.String())
	}
}
