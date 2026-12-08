// Coverage for the F18 command surface: usefulness and knowledge. Both
// handlers read or amend real stores in t.TempDir(); no shell, no env.
package cmdx

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"regulus-ai/internal/almanac"
)

func writeReuseEvents(t *testing.T, dir string, events []almanac.ReuseEvent) string {
	t.Helper()
	raw, err := json.Marshal(events)
	if err != nil {
		t.Fatalf("marshal events: %v", err)
	}
	path := filepath.Join(dir, "events.json")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatalf("write events: %v", err)
	}
	return path
}

func TestUsefulnessCmdCoverage(t *testing.T) {
	dir := t.TempDir()
	io, out, errb := cmdIO(dir)

	path := writeReuseEvents(t, dir, []almanac.ReuseEvent{
		{Query: "reused", Matched: []string{"m1"}, Reused: []string{"m1"}, Success: true, Retries: 0},
		{Query: "baseline", Matched: []string{"m2"}, Success: false, Retries: 2},
	})

	if code := io.UsefulnessCmd([]string{"--events", path}); code != 0 {
		t.Fatalf("text exit = %d stderr = %q", code, errb.String())
	}
	if !strings.Contains(out.String(), "usefulness runs=2") {
		t.Fatalf("text output must carry the summary, got %q", out.String())
	}

	out.Reset()
	if code := io.UsefulnessCmd([]string{"--events", path, "--json"}); code != 0 {
		t.Fatalf("json exit = %d stderr = %q", code, errb.String())
	}
	var u almanac.Usefulness
	if err := json.Unmarshal(out.Bytes(), &u); err != nil {
		t.Fatalf("json must decode the summary: %v %q", err, out.String())
	}
	if u.Runs != 2 || !u.Comparable {
		t.Fatalf("summary = %+v, want two comparable runs", u)
	}

	// One group empty: the handler must refuse to claim a comparison.
	oneGroup := writeReuseEvents(t, dir, []almanac.ReuseEvent{
		{Query: "only reused", Reused: []string{"m1"}, Success: true, Retries: 1},
	})
	out.Reset()
	if code := io.UsefulnessCmd([]string{"--events", oneGroup}); code != 0 {
		t.Fatalf("one-group exit = %d stderr = %q", code, errb.String())
	}
	if !strings.Contains(out.String(), "not claimed") {
		t.Fatalf("one-group output must refuse the comparison, got %q", out.String())
	}

	errb.Reset()
	if code := io.UsefulnessCmd(nil); code != 2 {
		t.Fatalf("missing events exit = %d, want 2", code)
	}
	if !strings.Contains(errb.String(), "usage:") {
		t.Fatalf("missing events must print usage, got %q", errb.String())
	}

	errb.Reset()
	if code := io.UsefulnessCmd([]string{"--events", filepath.Join(dir, "missing.json")}); code != 1 {
		t.Fatalf("missing file exit = %d, want 1", code)
	}
	if !strings.Contains(errb.String(), "usefulness:") {
		t.Fatalf("missing file must name the command, got %q", errb.String())
	}

	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	errb.Reset()
	if code := io.UsefulnessCmd([]string{"--events", bad}); code != 1 {
		t.Fatalf("invalid json exit = %d, want 1", code)
	}
	if !strings.Contains(errb.String(), "not a reuse-event array") {
		t.Fatalf("invalid json must explain itself, got %q", errb.String())
	}

	errb.Reset()
	if code := io.UsefulnessCmd([]string{"--events", path, "extra"}); code != 2 {
		t.Fatalf("positional exit = %d, want 2", code)
	}

	errb.Reset()
	if code := io.UsefulnessCmd([]string{"--bogus"}); code != 2 {
		t.Fatalf("unknown flag exit = %d, want 2", code)
	}
}

func TestKnowledgeCmdCoverage(t *testing.T) {
	dir := t.TempDir()
	io, out, errb := cmdIO(dir)

	if code := io.KnowledgeCmd([]string{"--help"}); code != 0 {
		t.Fatalf("help exit = %d stderr = %q", code, errb.String())
	}
	if !strings.Contains(out.String(), "usage: regulus knowledge") {
		t.Fatalf("help must print usage, got %q", out.String())
	}

	out.Reset()
	if code := io.KnowledgeCmd([]string{"-h"}); code != 0 {
		t.Fatalf("short help exit = %d", code)
	}

	errb.Reset()
	if code := io.KnowledgeCmd(nil); code != 2 {
		t.Fatalf("no subcommand exit = %d, want 2", code)
	}
	if !strings.Contains(errb.String(), "usage:") {
		t.Fatalf("no subcommand must print usage, got %q", errb.String())
	}

	errb.Reset()
	if code := io.KnowledgeCmd([]string{"verify"}); code != 2 {
		t.Fatalf("unknown subcommand exit = %d, want 2", code)
	}
	if !strings.Contains(errb.String(), "unknown subcommand") {
		t.Fatalf("unknown subcommand must explain itself, got %q", errb.String())
	}

	first, err := almanac.Save(dir, &almanac.Observation{
		Type: "discovery", Title: "corroborate", Content: "claim", Author: "a1",
	}, time.Now().UTC())
	if err != nil {
		t.Fatalf("save first: %v", err)
	}
	second, err := almanac.Save(dir, &almanac.Observation{
		Type: "discovery", Title: "revalidate", Content: "claim", Author: "a1",
	}, time.Now().UTC())
	if err != nil {
		t.Fatalf("save second: %v", err)
	}

	out.Reset()
	if code := io.KnowledgeCmd([]string{"corroborate", "--id", first.ID, "--source", "host-b"}); code != 0 {
		t.Fatalf("corroborate exit = %d stderr = %q", code, errb.String())
	}
	if !strings.Contains(out.String(), "amended") {
		t.Fatalf("corroborate must report the revision, got %q", out.String())
	}

	out.Reset()
	if code := io.KnowledgeCmd([]string{"revalidate", "--id", second.ID, "--by", "operator", "--ttl", "168h"}); code != 0 {
		t.Fatalf("revalidate exit = %d stderr = %q", code, errb.String())
	}
	if !strings.Contains(out.String(), "revalidated") {
		t.Fatalf("revalidate must report the renewal, got %q", out.String())
	}

	errb.Reset()
	if code := io.KnowledgeCmd([]string{"corroborate"}); code != 2 {
		t.Fatalf("corroborate without args exit = %d, want 2", code)
	}
	errb.Reset()
	if code := io.KnowledgeCmd([]string{"revalidate", "--id", second.ID, "--by", "operator"}); code != 2 {
		t.Fatalf("revalidate without ttl exit = %d, want 2", code)
	}
	errb.Reset()
	if code := io.KnowledgeCmd([]string{"corroborate", "--id", "ghost", "--source", "host-b"}); code != 1 {
		t.Fatalf("missing observation corroborate exit = %d, want 1", code)
	}
	errb.Reset()
	if code := io.KnowledgeCmd([]string{"revalidate", "--id", "ghost", "--by", "operator", "--ttl", "1h"}); code != 1 {
		t.Fatalf("missing observation revalidate exit = %d, want 1", code)
	}
	errb.Reset()
	if code := io.KnowledgeCorroborateCmd([]string{"--bogus"}); code != 2 {
		t.Fatalf("corroborate unknown flag exit = %d, want 2", code)
	}
	errb.Reset()
	if code := io.KnowledgeRevalidateCmd([]string{"--bogus"}); code != 2 {
		t.Fatalf("revalidate unknown flag exit = %d, want 2", code)
	}
}
