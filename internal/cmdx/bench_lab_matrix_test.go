// Thin deterministic tests for `regulus bench lab matrix`: resumable
// per-task matrices without bash loops. Portable: t.TempDir + fakes
// only, no heavy lab, no shell, no network. The stubs replace the
// benchLab* seams so real hosts never run; the matrix itself reuses
// BenchLabCompareCmd per task.
package cmdx

import (
	"context"
	"strings"
	"testing"

	"regulus-ai/internal/bench"
)

func TestBenchLabMatrixParseFail(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	io, _, errb := labTestIO(dir)
	if code := io.BenchLabMatrixCmd([]string{"--tasks", "AT1", "--agents", "baseline,anchored", "--bogus"}); code != 2 {
		t.Fatalf("unknown flag exit = %d, want 2", code)
	}
	if code := io.BenchLabMatrixCmd([]string{"--tasks", "", "--agents", "baseline,anchored"}); code != 2 {
		t.Fatalf("empty tasks exit = %d, want 2", code)
	}
	if code := io.BenchLabMatrixCmd([]string{"--agents", "baseline,anchored"}); code != 2 {
		t.Fatalf("missing tasks exit = %d, want 2", code)
	}
	if code := io.BenchLabMatrixCmd([]string{"--tasks", "AT1"}); code != 2 {
		t.Fatalf("missing agents exit = %d, want 2", code)
	}
	if code := io.BenchLabMatrixCmd([]string{"--tasks", "AT1", "--agents", "baseline,anchored", "extra"}); code != 2 {
		t.Fatalf("positional exit = %d, want 2", code)
	}
	if errb.Len() == 0 {
		t.Fatal("parse failures must explain themselves on stderr")
	}
}

func TestBenchLabMatrixUnknownTask(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	io, _, errb := labTestIO(dir)
	args := []string{"--tasks", "AT1,NOPE", "--agents", "baseline,anchored"}
	if code := io.BenchLabMatrixCmd(args); code != 2 {
		t.Fatalf("unknown task exit = %d, want 2", code)
	}
	if !strings.Contains(errb.String(), "NOPE") {
		t.Fatalf("unknown task must name it, got %q", errb.String())
	}
}

func TestBenchLabMatrixAggregatesExits(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	oldCmp, oldResolve, oldProbe := benchLabCompareFunc, benchLabResolveRunner, benchLabProbeFunc
	benchLabResolveRunner = func(host string) (bench.HeadlessAgent, string, int, bool) {
		return stubLabRunner{}, "", 0, true
	}
	benchLabProbeFunc = func() string { return "pv" }
	benchLabCompareFunc = func(_ context.Context, _ []bench.LabContestant, task bench.AgentTask, _ string, _ bench.LabConfig, _ string) (bench.LabComparison, error) {
		if task.ID == "AT1" {
			return bench.LabComparison{
				TaskID: "AT1", Split: "exploration",
				Results:   []bench.LabResult{cmpResult("baseline", bench.LabPass), cmpResult("anchored", bench.LabFail)},
				Evaluable: 2, Winner: "baseline", Reason: "best rank",
			}, nil
		}
		return bench.LabComparison{
			TaskID: task.ID, Split: "exploration",
			Results: []bench.LabResult{cmpResult("baseline", bench.LabTimeout), cmpResult("anchored", bench.LabInfraError)},
		}, nil
	}
	defer func() { benchLabCompareFunc, benchLabResolveRunner, benchLabProbeFunc = oldCmp, oldResolve, oldProbe }()
	io, out, _ := labTestIO(dir)
	args := []string{"--tasks", "AT1,AT2", "--agents", "baseline,anchored"}
	if code := io.BenchLabMatrixCmd(args); code != 1 {
		t.Fatalf("mixed exit = %d, want 1", code)
	}
	got := out.String()
	for _, want := range []string{"matrix AT1: exit 0", "matrix AT2: exit 1"} {
		if !strings.Contains(got, want) {
			t.Fatalf("matrix must print %q, got %q", want, got)
		}
	}
}

func TestBenchLabMatrixAllPassExitsZero(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	cmp := bench.LabComparison{
		TaskID: "AT1", Split: "exploration",
		Results:   []bench.LabResult{cmpResult("baseline", bench.LabPass), cmpResult("anchored", bench.LabFail)},
		Evaluable: 2, Winner: "baseline", Reason: "best rank",
	}
	stubLabCompareOK(t, cmp, nil)
	io, out, _ := labTestIO(dir)
	args := []string{"--tasks", "AT1,AT2", "--agents", "baseline,anchored"}
	if code := io.BenchLabMatrixCmd(args); code != 0 {
		t.Fatalf("all pass exit = %d, want 0", code)
	}
	if !strings.Contains(out.String(), "matrix AT1: exit 0") || !strings.Contains(out.String(), "matrix AT2: exit 0") {
		t.Fatalf("matrix must summarize every task, got %q", out.String())
	}
}

func TestBenchLabMatrixResumePropagated(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	parent := dir + "/matrix-ev"
	cmp := bench.LabComparison{
		TaskID: "AT1", Split: "exploration",
		Results:   []bench.LabResult{cmpResult("baseline", bench.LabPass), cmpResult("anchored", bench.LabFail)},
		Evaluable: 2, Winner: "baseline", Reason: "best rank",
	}
	stubLabCompareOK(t, cmp, nil)
	io, _, _ := labTestIO(dir)
	seed := []string{"--tasks", "AT1", "--agents", "baseline,anchored", "--evidence-parent", parent}
	if code := io.BenchLabMatrixCmd(seed); code != 0 {
		t.Fatalf("seed exit = %d, want 0", code)
	}
	oldCmp := benchLabCompareFunc
	benchLabCompareFunc = func(context.Context, []bench.LabContestant, bench.AgentTask, string, bench.LabConfig, string) (bench.LabComparison, error) {
		t.Fatal("resume must skip matching evaluable evidence without executing")
		return bench.LabComparison{}, nil
	}
	defer func() { benchLabCompareFunc = oldCmp }()
	io2, out2, _ := labTestIO(dir)
	resume := []string{"--tasks", "AT1", "--agents", "baseline,anchored", "--evidence-parent", parent, "--resume"}
	if code := io2.BenchLabMatrixCmd(resume); code != 0 {
		t.Fatalf("resume skip exit = %d, want 0", code)
	}
	if !strings.Contains(out2.String(), "skipped (resume)") {
		t.Fatalf("resume must surface the compare skip line, got %q", out2.String())
	}
	if !strings.Contains(out2.String(), "matrix AT1: exit 0") {
		t.Fatalf("resume must still summarize the task, got %q", out2.String())
	}
}

func TestBenchLabMatrixWithoutResumeRunsAll(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	parent := dir + "/matrix-ev"
	cmp := bench.LabComparison{
		TaskID: "AT1", Split: "exploration",
		Results:   []bench.LabResult{cmpResult("baseline", bench.LabPass), cmpResult("anchored", bench.LabFail)},
		Evaluable: 2, Winner: "baseline", Reason: "best rank",
	}
	stubLabCompareOK(t, cmp, nil)
	io, _, _ := labTestIO(dir)
	seed := []string{"--tasks", "AT1,AT2", "--agents", "baseline,anchored", "--evidence-parent", parent}
	if code := io.BenchLabMatrixCmd(seed); code != 0 {
		t.Fatalf("seed exit = %d, want 0", code)
	}
	calls := 0
	oldCmp := benchLabCompareFunc
	benchLabCompareFunc = func(_ context.Context, _ []bench.LabContestant, task bench.AgentTask, _ string, _ bench.LabConfig, _ string) (bench.LabComparison, error) {
		calls++
		out := cmp
		out.TaskID = task.ID
		for i := range out.Results {
			out.Results[i].TaskID = task.ID
		}
		return out, nil
	}
	defer func() { benchLabCompareFunc = oldCmp }()
	io2, _, _ := labTestIO(dir)
	rerun := []string{"--tasks", "AT1,AT2", "--agents", "baseline,anchored", "--evidence-parent", parent}
	if code := io2.BenchLabMatrixCmd(rerun); code != 0 {
		t.Fatalf("rerun exit = %d, want 0", code)
	}
	if calls != 2 {
		t.Fatalf("without --resume every task must rerun, got %d calls want 2", calls)
	}
}

func TestBenchLabMatrixContainerHostPropagated(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	parent := dir + "/matrix-ev"
	cmp := bench.LabComparison{
		TaskID: "AT1", Split: "exploration",
		Results:   []bench.LabResult{cmpResult("baseline", bench.LabPass), cmpResult("anchored", bench.LabFail)},
		Evaluable: 2, Winner: "baseline", Reason: "best rank",
	}
	var gotHost bool
	oldCmp := benchLabCompareFunc
	benchLabCompareFunc = func(_ context.Context, _ []bench.LabContestant, _ bench.AgentTask, _ string, cfg bench.LabConfig, _ string) (bench.LabComparison, error) {
		gotHost = cfg.ContainerHost
		return cmp, nil
	}
	defer func() { benchLabCompareFunc = oldCmp }()
	oldResolve, oldProbe := benchLabResolveRunner, benchLabProbeFunc
	benchLabResolveRunner = func(host string) (bench.HeadlessAgent, string, int, bool) {
		return stubLabRunner{}, "", 0, true
	}
	benchLabProbeFunc = func() string { return "pv" }
	defer func() { benchLabResolveRunner, benchLabProbeFunc = oldResolve, oldProbe }()
	io, _, _ := labTestIO(dir)
	args := []string{"--tasks", "AT1", "--agents", "baseline,anchored", "--evidence-parent", parent, "--container-host"}
	if code := io.BenchLabMatrixCmd(args); code != 0 {
		t.Fatalf("matrix exit = %d, want 0", code)
	}
	if !gotHost {
		t.Fatal("matrix must forward --container-host to each compare")
	}
}

func TestBenchLabUsagePreservesExisting(t *testing.T) {
	got := labUsage()
	for _, want := range []string{
		"regulus bench lab agents",
		"regulus bench lab run --agent",
		"regulus bench lab compare --agents",
		"regulus bench lab flow --agent",
		"regulus bench lab report --evidence-dir",
		"regulus bench lab matrix --tasks",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("usage must contain %q, got %q", want, got)
		}
	}
}
