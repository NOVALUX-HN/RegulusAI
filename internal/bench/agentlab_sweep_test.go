// Thin deterministic tests for the stray-fixture sweep: a host that
// resolves relative paths against the repo root (instead of the task
// workdir) must not pollute the repository. Only byte-identical copies
// of task fixtures are removed; everything else stays. Portable:
// t.TempDir only, no host, no network.
package bench

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"regulus-ai/internal/trace"
)

func TestSweepStrayFixtures(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{"in.txt": "x\n", "cfg.txt": "fixture\n"}
	mustWrite := func(name, body string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("in.txt", "x\n")          // identical stray: remove
	mustWrite("cfg.txt", "user config") // same name, user content: keep
	mustWrite("notes.txt", "mine")      // unrelated: keep
	removed := sweepStrayFixtures(root, files)
	if len(removed) != 1 || removed[0] != "in.txt" {
		t.Fatalf("removed = %v, want [in.txt]", removed)
	}
	for name, want := range map[string]string{"cfg.txt": "user config", "notes.txt": "mine"} {
		raw, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || string(raw) != want {
			t.Fatalf("%s must stay untouched, got %q err %v", name, raw, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "in.txt")); !os.IsNotExist(err) {
		t.Fatalf("stray in.txt must be gone, stat err = %v", err)
	}
}

func TestSweepStrayFixturesSkipsTraversal(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Dir(root)
	marker := filepath.Join(parent, "sweep-guard.txt")
	if err := os.WriteFile(marker, []byte("guard"), 0o644); err != nil {
		t.Skip("cannot write guard file next to temp dir")
	}
	defer os.Remove(marker)
	removed := sweepStrayFixtures(root, map[string]string{"../sweep-guard.txt": "guard"})
	if len(removed) != 0 {
		t.Fatalf("traversal names must never match, removed = %v", removed)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("guard file outside root must survive: %v", err)
	}
}

func TestSweepStrayFixturesEmpty(t *testing.T) {
	if got := sweepStrayFixtures("", map[string]string{"a": "b"}); len(got) != 0 {
		t.Fatalf("empty root must sweep nothing, got %v", got)
	}
	if got := sweepStrayFixtures(t.TempDir(), nil); len(got) != 0 {
		t.Fatalf("no fixtures must sweep nothing, got %v", got)
	}
}

// labStrayAgent behaves like a host that leaks: it writes the fixed
// workdir files and additionally drops identical fixture copies in the
// repo root, like opencode resolving relative paths against its
// startup directory.
type labStrayAgent struct {
	*labFixAgent
	root  string
	stray map[string]string
}

func (a *labStrayAgent) Run(ctx context.Context, workdir, prompt, model string) (string, trace.HostUsage, error) {
	for name, body := range a.stray {
		if err := os.WriteFile(filepath.Join(a.root, name), []byte(body), 0o644); err != nil {
			return "", trace.HostUsage{}, err
		}
	}
	return a.labFixAgent.Run(ctx, workdir, prompt, model)
}

func TestRunLabSweepsStrayRootCopies(t *testing.T) {
	root := t.TempDir()
	task := labShellTask() // Files: {"in.txt": "x\n"}
	if err := os.WriteFile(filepath.Join(root, "cfg.txt"), []byte("user config"), 0o644); err != nil {
		t.Fatal(err)
	}
	agent := mustLabAgent(t, "anchored")
	runner := &labStrayAgent{
		labFixAgent: &labFixAgent{
			writes: map[string]string{"out.txt": "fixed\n"},
			usage:  trace.HostUsage{InputTokens: 3, OutputTokens: 1, Source: trace.SourceMeasuredHost},
		},
		root:  root,
		stray: map[string]string{"in.txt": "x\n"},
	}
	res := RunLab(context.Background(), runner, agent, task, "exploration",
		LabConfig{Mode: LabModeSingle, Agent: "anchored", Task: "LAB1", Seed: 11}, root)
	if res.Verdict != LabPass {
		t.Fatalf("verdict = %q (%v), want pass: sweep must not break the run", res.Verdict, res.Errors)
	}
	if _, err := os.Stat(filepath.Join(root, "in.txt")); !os.IsNotExist(err) {
		t.Fatalf("stray fixture copy must be swept from the repo root, stat err = %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "cfg.txt"))
	if err != nil || string(raw) != "user config" {
		t.Fatalf("user files must survive the sweep, got %q err %v", raw, err)
	}
}
