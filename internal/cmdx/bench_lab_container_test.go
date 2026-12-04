// Agent Lab container flags (TDD RED): --container/--container-image
// parse, config defaulting, resume matching and matrix passthrough.
// No hosts, no shell, no network: stubs only.
package cmdx

import (
	"context"
	"strings"
	"testing"

	"regulus-ai/internal/bench"
)

func TestParseBenchLabContainerFlags(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	io, _, _ := labTestIO(dir)
	opts, code, ok := parseBenchLabFlags(bench.LabModeSingle,
		[]string{"--agent", "baseline", "--task", "AT1", "--container", "--container-image", "custom:img"}, io.Stderr)
	if !ok || code != 0 {
		t.Fatalf("parse ok=%v code=%d, want ok/0", ok, code)
	}
	if !opts.container || opts.containerImage != "custom:img" {
		t.Fatalf("flags not parsed: %+v", opts)
	}
	opts2, _, ok2 := parseBenchLabFlags(bench.LabModeSingle,
		[]string{"--agent", "baseline", "--task", "AT1"}, io.Stderr)
	if !ok2 {
		t.Fatal("bare parse must succeed")
	}
	if opts2.container || opts2.containerImage != "" {
		t.Fatalf("bare defaults must be off/empty: %+v", opts2)
	}
}

func TestResolveBenchLabConfigContainerDefaults(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	_, _, errb := labTestIO(dir)
	corpus := bench.AgentCorpus()
	splits := bench.AgentSplits{Seed: 7}
	opts := labOptions{mode: bench.LabModeSingle, agent: "baseline", task: "AT1", container: true, hasContainer: true}
	cfg, code, ok := resolveBenchLabConfig(opts, corpus, splits, errb)
	if !ok || code != 0 {
		t.Fatalf("resolve ok=%v code=%d, want ok/0", ok, code)
	}
	if !cfg.Container || cfg.ContainerImage != bench.DefaultLabCheckImage {
		t.Fatalf("--container without image must default to %q, got %+v", bench.DefaultLabCheckImage, cfg)
	}
	opts = labOptions{mode: bench.LabModeSingle, agent: "baseline", task: "AT1", container: true, containerImage: "custom:img", hasContainer: true, hasContainerImage: true}
	cfg, _, ok = resolveBenchLabConfig(opts, corpus, splits, errb)
	if !ok || cfg.ContainerImage != "custom:img" {
		t.Fatalf("explicit image must be kept: %+v", cfg)
	}
	opts = labOptions{mode: bench.LabModeSingle, agent: "baseline", task: "AT1"}
	cfg, _, ok = resolveBenchLabConfig(opts, corpus, splits, errb)
	if !ok || cfg.Container || cfg.ContainerImage != "" {
		t.Fatalf("bare resolve must stay off/empty: %+v", cfg)
	}
}

func TestLabEvidenceMatchesContainerFields(t *testing.T) {
	base := bench.LabConfig{Mode: bench.LabModeCompare, Agents: []string{"baseline", "anchored"}, Task: "AT1", Seed: 7, SuiteVersion: bench.AgentSuiteVersion}
	if !labEvidenceMatches(base, base) {
		t.Fatal("identical configs must match")
	}
	other := base
	other.Container = true
	other.ContainerImage = bench.DefaultLabCheckImage
	if labEvidenceMatches(base, other) {
		t.Fatal("container mismatch must not match (sandbox differs)")
	}
	other = base
	other.Container = true
	other.ContainerImage = bench.DefaultLabCheckImage
	mine := other
	mine.ContainerImage = "custom:img"
	if labEvidenceMatches(other, mine) {
		t.Fatal("container image mismatch must not match")
	}
	if !labEvidenceMatches(other, other) {
		t.Fatal("identical container configs must match")
	}
}

func TestBenchLabMatrixContainerPassthrough(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	var seen []bench.LabConfig
	oldCmp, oldResolve, oldProbe := benchLabCompareFunc, benchLabResolveRunner, benchLabProbeFunc
	benchLabResolveRunner = func(host string) (bench.HeadlessAgent, string, int, bool) {
		return stubLabRunner{}, "", 0, true
	}
	benchLabProbeFunc = func() string { return "pv" }
	benchLabCompareFunc = func(_ context.Context, _ []bench.LabContestant, task bench.AgentTask, _ string, cfg bench.LabConfig, _ string) (bench.LabComparison, error) {
		seen = append(seen, cfg)
		return bench.LabComparison{
			TaskID: task.ID, Split: "exploration",
			Results:   []bench.LabResult{cmpResult("baseline", bench.LabPass), cmpResult("anchored", bench.LabFail)},
			Evaluable: 2, Winner: "baseline", Reason: "best rank",
		}, nil
	}
	defer func() { benchLabCompareFunc, benchLabResolveRunner, benchLabProbeFunc = oldCmp, oldResolve, oldProbe }()
	io, _, _ := labTestIO(dir)
	args := []string{"--tasks", "AT1", "--agents", "baseline,anchored", "--container", "--container-image", "custom:img"}
	if code := io.BenchLabMatrixCmd(args); code != 0 {
		t.Fatalf("matrix exit = %d, want 0", code)
	}
	if len(seen) != 1 {
		t.Fatalf("compare calls = %d, want 1", len(seen))
	}
	if !seen[0].Container || seen[0].ContainerImage != "custom:img" {
		t.Fatalf("matrix must pass container flags through, got %+v", seen[0])
	}
}

func TestBenchLabUsageMentionsContainer(t *testing.T) {
	got := labUsage()
	for _, want := range []string{"--container", "--container-image"} {
		if !strings.Contains(got, want) {
			t.Fatalf("usage must mention %q, got %q", want, got)
		}
	}
}
