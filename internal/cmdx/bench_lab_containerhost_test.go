// Agent Lab container host (TDD RED): --container-host runs the
// headless host jailed in Docker (image from --container-image),
// reusing the WSL-aware Docker resolution, mount translation and
// jailed env of container checks. No hosts, no shell, no network:
// stubs only.
package cmdx

import (
	"context"
	"strings"
	"testing"

	"regulus-ai/internal/bench"
)

func TestParseBenchLabContainerHostFlags(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	io, _, _ := labTestIO(dir)
	opts, code, ok := parseBenchLabFlags(bench.LabModeSingle,
		[]string{"--agent", "baseline", "--task", "AT1", "--container-host", "--container-image", "custom:img"}, io.Stderr)
	if !ok || code != 0 {
		t.Fatalf("parse ok=%v code=%d, want ok/0", ok, code)
	}
	if !opts.containerHost || opts.containerImage != "custom:img" {
		t.Fatalf("flags not parsed: %+v", opts)
	}
	opts2, _, ok2 := parseBenchLabFlags(bench.LabModeSingle,
		[]string{"--agent", "baseline", "--task", "AT1"}, io.Stderr)
	if !ok2 {
		t.Fatal("bare parse must succeed")
	}
	if opts2.containerHost {
		t.Fatalf("bare default must be off: %+v", opts2)
	}
}

func TestResolveBenchLabConfigContainerHostDefaults(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	_, _, errb := labTestIO(dir)
	corpus := bench.AgentCorpus()
	splits := bench.AgentSplits{Seed: 7}
	opts := labOptions{mode: bench.LabModeSingle, agent: "baseline", task: "AT1", containerHost: true, hasContainerHost: true}
	cfg, code, ok := resolveBenchLabConfig(opts, corpus, splits, errb)
	if !ok || code != 0 {
		t.Fatalf("resolve ok=%v code=%d, want ok/0", ok, code)
	}
	if !cfg.ContainerHost || cfg.ContainerImage != bench.DefaultLabCheckImage {
		t.Fatalf("--container-host without image must default to %q, got %+v", bench.DefaultLabCheckImage, cfg)
	}
	opts = labOptions{mode: bench.LabModeSingle, agent: "baseline", task: "AT1",
		containerHost: true, containerImage: "custom:img", hasContainerHost: true, hasContainerImage: true}
	cfg, _, ok = resolveBenchLabConfig(opts, corpus, splits, errb)
	if !ok || !cfg.ContainerHost || cfg.ContainerImage != "custom:img" {
		t.Fatalf("explicit image must be kept with the flag: %+v", cfg)
	}
	opts = labOptions{mode: bench.LabModeSingle, agent: "baseline", task: "AT1"}
	cfg, _, ok = resolveBenchLabConfig(opts, corpus, splits, errb)
	if !ok || cfg.ContainerHost {
		t.Fatalf("bare resolve must stay off: %+v", cfg)
	}
}

func TestResolveBenchLabConfigContainerHostRefusesWithConfig(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	io, _, _ := labTestIO(dir)
	cfg := dir + "/cfg.json"
	args := []string{"--config", cfg, "--container-host", "--agent", "baseline", "--task", "AT1"}
	if code := io.BenchLabRunCmd(bench.LabModeSingle, args); code != 2 {
		t.Fatalf("config+container-host exit = %d, want 2", code)
	}
}

func TestLabEvidenceMatchesContainerHost(t *testing.T) {
	base := bench.LabConfig{Mode: bench.LabModeSingle, Agent: "baseline", Task: "AT1", Seed: 7, SuiteVersion: bench.AgentSuiteVersion}
	if !labEvidenceMatches(base, base) {
		t.Fatal("identical configs must match")
	}
	other := base
	other.ContainerHost = true
	other.ContainerImage = bench.DefaultLabCheckImage
	if labEvidenceMatches(base, other) {
		t.Fatal("container-host mismatch must not match (sandbox differs)")
	}
	if !labEvidenceMatches(other, other) {
		t.Fatal("identical container-host configs must match")
	}
}

func TestBenchLabRunContainerHostPassthrough(t *testing.T) {
	dir := t.TempDir()
	repoSplits(t)
	var seen bench.LabConfig
	oldRun, oldResolve, oldProbe := benchLabRunFunc, benchLabResolveRunner, benchLabProbeFunc
	benchLabResolveRunner = func(host string) (bench.HeadlessAgent, string, int, bool) {
		return stubLabRunner{}, "", 0, true
	}
	benchLabRunFunc = func(_ context.Context, _ bench.HeadlessAgent, _ bench.LabAgent, _ bench.AgentTask, _ string, cfg bench.LabConfig, _ string) bench.LabResult {
		seen = cfg
		return passLabResult()
	}
	benchLabProbeFunc = func() string { return "pv" }
	defer func() { benchLabRunFunc, benchLabResolveRunner, benchLabProbeFunc = oldRun, oldResolve, oldProbe }()
	io, _, _ := labTestIO(dir)
	args := []string{"--agent", "baseline", "--task", "AT1", "--container-host"}
	if code := io.BenchLabRunCmd(bench.LabModeSingle, args); code != 0 {
		t.Fatalf("container-host run exit = %d, want 0", code)
	}
	if !seen.ContainerHost || seen.ContainerImage != bench.DefaultLabCheckImage {
		t.Fatalf("run must pass the host flag through with the default image, got %+v", seen)
	}
}

func TestBenchLabUsageMentionsContainerHost(t *testing.T) {
	got := labUsage()
	if !strings.Contains(got, "--container-host") {
		t.Fatalf("usage must mention --container-host, got %q", got)
	}
}
