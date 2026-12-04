// Thin deterministic tests for `regulus bench lab ralph`: a bounded
// promise loop (Ralph-style) reusing BenchLabCompareCmd per task.
// Portable: t.TempDir + fakes only, no heavy lab, no shell, no
// network. The stubs replace the benchLab* seams so real hosts never
// run; promise evaluation observes the seam results in-process.
package cmdx

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"regulus-ai/internal/bench"
)

func ralphResult(task, agent, verdict string) bench.LabResult {
	return bench.LabResult{
		AgentID: agent, TaskID: task, Split: "exploration",
		RunID: "r-" + task + "-" + agent, AgentExecutionID: "a-" + agent, SessionID: "s",
		Verdict: verdict, DurationMS: 5, TraceHint: "hint-" + agent,
		Outcome: bench.AgentOutcome{Host: "opencode"},
	}
}

func ralphEvaluable(task string) bench.LabComparison {
	return bench.LabComparison{
		TaskID: task, Split: "exploration",
		Results: []bench.LabResult{
			ralphResult(task, "baseline", bench.LabPass),
			ralphResult(task, "anchored", bench.LabFail),
		},
		Evaluable: 2, Winner: "baseline", Reason: "best rank",
	}
}

func stubRalphSeams(t *testing.T, cmp func(task bench.AgentTask) (bench.LabComparison, error)) {
	t.Helper()
	oldCmp, oldResolve, oldProbe := benchLabCompareFunc, benchLabResolveRunner, benchLabProbeFunc
	benchLabResolveRunner = func(host string) (bench.HeadlessAgent, string, int, bool) {
		return stubLabRunner{}, "", 0, true
	}
	benchLabProbeFunc = func() string { return "pv" }
	benchLabCompareFunc = func(_ context.Context, _ []bench.LabContestant, task bench.AgentTask, _ string, _ bench.LabConfig, _ string) (bench.LabComparison, error) {
		return cmp(task)
	}
	t.Cleanup(func() {
		benchLabCompareFunc, benchLabResolveRunner, benchLabProbeFunc = oldCmp, oldResolve, oldProbe
	})
}

func TestBenchLabRalphHelp(t *testing.T) {
	dir := t.TempDir()
	io, out, _ := labTestIO(dir)
	if code := io.BenchLabRalphCmd([]string{"--help"}); code != 0 {
		t.Fatalf("help exit = %d, want 0", code)
	}
	if !strings.Contains(out.String(), "regulus bench lab ralph") {
		t.Fatalf("help must name the subcommand, got %q", out.String())
	}
}

func TestBenchLabRalphParseFail(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	io, _, errb := labTestIO(dir)
	bad := [][]string{
		{"--tasks", "AT1", "--agents", "baseline,anchored", "--bogus"},
		{"--agents", "baseline,anchored"},
		{"--tasks", "AT1"},
		{"--tasks", "", "--agents", "baseline,anchored"},
		{"--tasks", "AT1", "--agents", "baseline"},
		{"--tasks", "AT1", "--agents", "baseline,anchored", "extra"},
		{"--tasks", "AT1", "--agents", "baseline,anchored", "--max-iters", "0"},
		{"--tasks", "AT1", "--agents", "baseline,anchored", "--max-iters", "-1"},
		{"--tasks", "AT1", "--agents", "baseline,anchored", "--max-iters", "x"},
		{"--tasks", "AT1", "--agents", "baseline,anchored", "--promise", "bogus"},
		{"--tasks", "AT1", "--agents", "baseline,anchored", "--promise", "agent:"},
		{"--tasks", "AT1", "--agents", "baseline,anchored", "--promise", "agent:nope"},
		{"--tasks", "NOPE", "--agents", "baseline,anchored"},
	}
	for _, args := range bad {
		if code := io.BenchLabRalphCmd(args); code != 2 {
			t.Fatalf("ralph %v exit = %d, want 2", args, code)
		}
	}
	if errb.Len() == 0 {
		t.Fatal("parse failures must explain themselves on stderr")
	}
}

func TestBenchLabRalphUnknownPromiseAgent(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	io, _, errb := labTestIO(dir)
	args := []string{"--tasks", "AT1", "--agents", "baseline,anchored", "--promise", "agent:nope"}
	if code := io.BenchLabRalphCmd(args); code != 2 {
		t.Fatalf("unknown promise agent exit = %d, want 2", code)
	}
	if !strings.Contains(errb.String(), "nope") {
		t.Fatalf("unknown promise agent must name it, got %q", errb.String())
	}
}

func TestBenchLabRalphPromiseMetFirstTry(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	calls := map[string]int{}
	stubRalphSeams(t, func(task bench.AgentTask) (bench.LabComparison, error) {
		calls[task.ID]++
		return ralphEvaluable(task.ID), nil
	})
	io, out, _ := labTestIO(dir)
	args := []string{"--tasks", "AT1,AT2", "--agents", "baseline,anchored"}
	if code := io.BenchLabRalphCmd(args); code != 0 {
		t.Fatalf("first-try exit = %d, want 0", code)
	}
	if len(calls) != 2 || calls["AT1"] != 1 || calls["AT2"] != 1 {
		t.Fatalf("each task must run exactly once on first-try success, got %+v", calls)
	}
	got := out.String()
	for _, want := range []string{"ralph iter 1: 2/2 promise-met", "ralph DONE promise met (1)"} {
		if !strings.Contains(got, want) {
			t.Fatalf("first-try must print %q, got %q", want, got)
		}
	}
}

func TestBenchLabRalphRetryInconclusiveUntilPromise(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	calls := map[string]int{}
	stubRalphSeams(t, func(task bench.AgentTask) (bench.LabComparison, error) {
		calls[task.ID]++
		if calls[task.ID] == 1 {
			return bench.LabComparison{
				TaskID: task.ID, Split: "exploration",
				Results: []bench.LabResult{
					ralphResult(task.ID, "baseline", bench.LabTimeout),
					ralphResult(task.ID, "anchored", bench.LabInfraError),
				},
			}, nil
		}
		out := ralphEvaluable(task.ID)
		return out, nil
	})
	io, out, _ := labTestIO(dir)
	args := []string{"--tasks", "AT1,AT2", "--agents", "baseline,anchored", "--promise", "agent:baseline", "--max-iters", "3"}
	if code := io.BenchLabRalphCmd(args); code != 0 {
		t.Fatalf("retry exit = %d, want 0", code)
	}
	if calls["AT1"] != 2 || calls["AT2"] != 2 {
		t.Fatalf("inconclusive tasks must rerun until promise, got %+v", calls)
	}
	got := out.String()
	for _, want := range []string{
		"ralph iter 1: 0/2 promise-met",
		"ralph iter 2: 2/2 promise-met",
		"ralph DONE promise met (2)",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("retry must print %q, got %q", want, got)
		}
	}
}

func TestBenchLabRalphMaxItersStop(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	calls := 0
	stubRalphSeams(t, func(task bench.AgentTask) (bench.LabComparison, error) {
		calls++
		// Evaluable but never the promised agent: the loop must exhaust.
		return bench.LabComparison{
			TaskID: task.ID, Split: "exploration",
			Results: []bench.LabResult{
				ralphResult(task.ID, "baseline", bench.LabFail),
				ralphResult(task.ID, "anchored", bench.LabPass),
			},
			Evaluable: 2, Winner: "anchored", Reason: "best rank",
		}, nil
	})
	io, out, _ := labTestIO(dir)
	args := []string{"--tasks", "AT1,AT2", "--agents", "baseline,anchored", "--promise", "agent:baseline", "--max-iters", "2"}
	if code := io.BenchLabRalphCmd(args); code != 1 {
		t.Fatalf("exhausted exit = %d, want 1", code)
	}
	if calls != 4 {
		t.Fatalf("every pending task must rerun every iter, got %d calls want 4", calls)
	}
	got := out.String()
	for _, want := range []string{
		"ralph iter 1: 0/2 promise-met",
		"ralph iter 2: 0/2 promise-met",
		"ralph STOPPED promise unmet after 2 iters (AT1,AT2)",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("exhausted loop must print %q, got %q", want, got)
		}
	}
}

func TestBenchLabRalphPassthrough(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	type capture struct {
		task     string
		agents   []string
		cfg      bench.LabConfig
		evidence bool
	}
	var got []capture
	oldCmp := benchLabCompareFunc
	benchLabCompareFunc = func(_ context.Context, cs []bench.LabContestant, task bench.AgentTask, _ string, cfg bench.LabConfig, _ string) (bench.LabComparison, error) {
		ids := make([]string, 0, len(cs))
		for _, c := range cs {
			ids = append(ids, c.Agent.ID)
		}
		got = append(got, capture{task: task.ID, agents: ids, cfg: cfg})
		return ralphEvaluable(task.ID), nil
	}
	defer func() { benchLabCompareFunc = oldCmp }()
	oldResolve, oldProbe := benchLabResolveRunner, benchLabProbeFunc
	benchLabResolveRunner = func(host string) (bench.HeadlessAgent, string, int, bool) {
		return stubLabRunner{}, "", 0, true
	}
	benchLabProbeFunc = func() string { return "pv" }
	defer func() { benchLabResolveRunner, benchLabProbeFunc = oldResolve, oldProbe }()
	io, _, _ := labTestIO(dir)
	args := []string{
		"--tasks", "AT1", "--agents", "baseline,anchored",
		"--model", "M", "--seed", "7", "--retries", "2", "--budget-s", "30",
		"--variant", "v", "--host", "some-host",
	}
	if code := io.BenchLabRalphCmd(args); code != 0 {
		t.Fatalf("passthrough exit = %d, want 0", code)
	}
	if len(got) != 1 {
		t.Fatalf("passthrough calls = %d, want 1", len(got))
	}
	c := got[0]
	if c.task != "AT1" || len(c.agents) != 2 || c.agents[0] != "baseline" || c.agents[1] != "anchored" {
		t.Fatalf("compare must receive the task and both agents, got %+v", c)
	}
	if c.cfg.Model != "M" || c.cfg.Seed != 7 || c.cfg.Retries != 2 || c.cfg.BudgetS != 30 || c.cfg.Variant != "v" || c.cfg.Host != "some-host" {
		t.Fatalf("compare must receive every passthrough flag, got %+v", c.cfg)
	}
}

func TestBenchLabRalphDefaultsNotForwarded(t *testing.T) {
	dir := t.TempDir()
	splitsPath := repoSplits(t)
	var seeds []int64
	stubRalphSeams(t, func(task bench.AgentTask) (bench.LabComparison, error) {
		return ralphEvaluable(task.ID), nil
	})
	oldCmp := benchLabCompareFunc
	benchLabCompareFunc = func(_ context.Context, _ []bench.LabContestant, task bench.AgentTask, _ string, cfg bench.LabConfig, _ string) (bench.LabComparison, error) {
		seeds = append(seeds, cfg.Seed)
		return ralphEvaluable(task.ID), nil
	}
	defer func() { benchLabCompareFunc = oldCmp }()
	io, _, _ := labTestIO(dir)
	if code := io.BenchLabRalphCmd([]string{"--tasks", "AT1", "--agents", "baseline,anchored"}); code != 0 {
		t.Fatalf("defaults exit = %d, want 0", code)
	}
	splits, err := bench.LoadAgentSplits(os.Getenv("REGULUS_AGENT_SPLITS"), bench.AgentCorpus())
	if err != nil {
		t.Fatalf("splits must load in test: %v (path %s)", err, splitsPath)
	}
	if len(seeds) != 1 || seeds[0] != splits.Seed {
		t.Fatalf("unset --seed must fall back to the splits seed %d, got %v", splits.Seed, seeds)
	}
}

func TestBenchLabRalphEvidenceParentResume(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	parent := filepath.Join(dir, "ralph-ev")
	stubRalphSeams(t, func(task bench.AgentTask) (bench.LabComparison, error) {
		return ralphEvaluable(task.ID), nil
	})
	io, _, _ := labTestIO(dir)
	seed := []string{"--tasks", "AT1", "--agents", "baseline,anchored", "--evidence-parent", parent, "--promise", "agent:baseline"}
	if code := io.BenchLabRalphCmd(seed); code != 0 {
		t.Fatalf("seed exit = %d, want 0", code)
	}
	if _, err := os.Stat(filepath.Join(parent, "AT1", "config.json")); err != nil {
		t.Fatalf("evidence-parent must map to one evidence dir per task: %v", err)
	}
	oldCmp := benchLabCompareFunc
	benchLabCompareFunc = func(context.Context, []bench.LabContestant, bench.AgentTask, string, bench.LabConfig, string) (bench.LabComparison, error) {
		t.Fatal("resume must skip matching evaluable evidence without executing")
		return bench.LabComparison{}, nil
	}
	defer func() { benchLabCompareFunc = oldCmp }()
	io2, out2, _ := labTestIO(dir)
	resume := []string{"--tasks", "AT1", "--agents", "baseline,anchored", "--evidence-parent", parent, "--resume", "--promise", "agent:baseline"}
	if code := io2.BenchLabRalphCmd(resume); code != 0 {
		t.Fatalf("resume skip exit = %d, want 0", code)
	}
	got := out2.String()
	for _, want := range []string{"skipped (resume)", "ralph iter 1: 1/1 promise-met", "ralph DONE promise met (1)"} {
		if !strings.Contains(got, want) {
			t.Fatalf("resume must print %q, got %q", want, got)
		}
	}
}
