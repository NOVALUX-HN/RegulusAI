// Coverage for the command handlers the CRAP gate flagged: protocol,
// duplication, exec-backend and the two recovery views. Each test drives
// the real handler over real stores in t.TempDir(); no shell, no env.
package cmdx

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"regulus-ai/internal/duplication"
	"regulus-ai/internal/recovery"
)

func TestProtocolCmdCoverage(t *testing.T) {
	io, out, errb := cmdIO(t.TempDir())

	if code := io.ProtocolCmd(nil); code != 0 {
		t.Fatalf("text exit = %d stderr = %q", code, errb.String())
	}
	if !strings.Contains(out.String(), "engineering protocol:") {
		t.Fatalf("text output must carry the header, got %q", out.String())
	}

	out.Reset()
	if code := io.ProtocolCmd([]string{"--json"}); code != 0 {
		t.Fatalf("json exit = %d stderr = %q", code, errb.String())
	}
	var entries []map[string]any
	if err := json.Unmarshal(out.Bytes(), &entries); err != nil || len(entries) == 0 {
		t.Fatalf("json must decode the table: %v %q", err, out.String())
	}

	out.Reset()
	if code := io.ProtocolCmd([]string{"--enforcement", "enforced"}); code != 0 {
		t.Fatalf("filtered exit = %d stderr = %q", code, errb.String())
	}
	if !strings.Contains(out.String(), "showing") {
		t.Fatalf("filtered header must say showing, got %q", out.String())
	}

	errb.Reset()
	if code := io.ProtocolCmd([]string{"--enforcement", "bogus"}); code != 2 {
		t.Fatalf("unknown enforcement exit = %d, want 2", code)
	}
	if !strings.Contains(errb.String(), "no practice") {
		t.Fatalf("unknown enforcement must explain itself, got %q", errb.String())
	}

	errb.Reset()
	if code := io.ProtocolCmd([]string{"extra"}); code != 2 {
		t.Fatalf("positional exit = %d, want 2", code)
	}
	if !strings.Contains(errb.String(), "usage:") {
		t.Fatalf("positional must print usage, got %q", errb.String())
	}

	errb.Reset()
	if code := io.ProtocolCmd([]string{"--bogus"}); code != 2 {
		t.Fatalf("unknown flag exit = %d, want 2", code)
	}
}

func TestDuplicationCmdCoverage(t *testing.T) {
	dir := t.TempDir()
	src := `package p

func a(x int) int {
	if x > 0 {
		return x + 1
	}
	return x - 1
}

func b(y int) int {
	if y > 0 {
		return y + 1
	}
	return y - 1
}
`
	if err := os.WriteFile(filepath.Join(dir, "p.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	io, out, errb := cmdIO(dir)

	if code := io.DuplicationCmd([]string{"--root", dir, "--min-tokens", "5"}); code != 0 {
		t.Fatalf("text exit = %d stderr = %q", code, errb.String())
	}
	if !strings.Contains(out.String(), "structural duplication:") {
		t.Fatalf("text output must carry the report, got %q", out.String())
	}

	out.Reset()
	if code := io.DuplicationCmd([]string{"--root", dir, "--min-tokens", "5", "--json"}); code != 0 {
		t.Fatalf("json exit = %d stderr = %q", code, errb.String())
	}
	var rep duplication.Report
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("json must decode the report: %v %q", err, out.String())
	}
	if len(rep.Clones) == 0 {
		t.Fatalf("two identical functions must be a clone: %+v", rep)
	}

	out.Reset()
	if code := io.DuplicationCmd([]string{"--root", t.TempDir()}); code != 0 {
		t.Fatalf("empty root exit = %d stderr = %q", code, errb.String())
	}
	if !strings.Contains(out.String(), "no structural clone") {
		t.Fatalf("empty root must say no clone, got %q", out.String())
	}

	errb.Reset()
	if code := io.DuplicationCmd([]string{"--root", filepath.Join(dir, "missing")}); code != 1 {
		t.Fatalf("missing root exit = %d, want 1", code)
	}
	if !strings.Contains(errb.String(), "duplication:") {
		t.Fatalf("missing root must name the command, got %q", errb.String())
	}

	errb.Reset()
	if code := io.DuplicationCmd([]string{"extra"}); code != 2 {
		t.Fatalf("positional exit = %d, want 2", code)
	}

	errb.Reset()
	if code := io.DuplicationCmd([]string{"--bogus"}); code != 2 {
		t.Fatalf("unknown flag exit = %d, want 2", code)
	}
}

func TestExecBackendCmdCoverage(t *testing.T) {
	io, out, errb := cmdIO(t.TempDir())

	if code := io.ExecBackendCmd([]string{"--json"}); code != 0 {
		t.Fatalf("json exit = %d stderr = %q", code, errb.String())
	}
	var rep execBackendReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("json must decode the report: %v %q", err, out.String())
	}

	out.Reset()
	if code := io.ExecBackendCmd(nil); code != 0 {
		t.Fatalf("text exit = %d stderr = %q", code, errb.String())
	}
	if !strings.Contains(out.String(), "exec-backend:") {
		t.Fatalf("text output must carry the decision, got %q", out.String())
	}

	errb.Reset()
	if code := io.ExecBackendCmd([]string{"--backend", "none"}); code != 1 {
		t.Fatalf("none backend exit = %d, want 1", code)
	}

	errb.Reset()
	if code := io.ExecBackendCmd([]string{"--backend", "bogus"}); code != 1 {
		t.Fatalf("invalid backend exit = %d, want 1", code)
	}
	if !strings.Contains(errb.String(), "exec-backend:") {
		t.Fatalf("invalid backend must name the command, got %q", errb.String())
	}

	errb.Reset()
	if code := io.ExecBackendCmd([]string{"extra"}); code != 2 {
		t.Fatalf("positional exit = %d, want 2", code)
	}

	errb.Reset()
	if code := io.ExecBackendCmd([]string{"--bogus"}); code != 2 {
		t.Fatalf("unknown flag exit = %d, want 2", code)
	}
}

func TestRecoveryProgressAndOutcomesCoverage(t *testing.T) {
	dir := t.TempDir()
	io, out, errb := cmdIO(dir)

	if code := io.RecoveryProgressCmd(nil); code != 2 {
		t.Fatalf("progress without run exit = %d, want 2", code)
	}
	if !strings.Contains(errb.String(), "usage:") {
		t.Fatalf("progress without run must print usage, got %q", errb.String())
	}

	errb.Reset()
	if code := io.RecoveryProgressCmd([]string{"--run", "r1", "extra"}); code != 2 {
		t.Fatalf("progress positional exit = %d, want 2", code)
	}

	errb.Reset()
	if code := io.RecoveryProgressCmd([]string{"--bogus"}); code != 2 {
		t.Fatalf("progress unknown flag exit = %d, want 2", code)
	}

	errb.Reset()
	if code := io.RecoveryProgressCmd([]string{"--run", "ghost"}); code != 1 {
		t.Fatalf("progress missing run exit = %d, want 1", code)
	}
	if !strings.Contains(errb.String(), "recovery") {
		t.Fatalf("progress missing run must name recovery, got %q", errb.String())
	}

	seedResumeRun(t, dir, "r1", "t1", "a1", recovery.StateRunning)

	out.Reset()
	if code := io.RecoveryProgressCmd([]string{"--run", "r1"}); code != 0 {
		t.Fatalf("progress text exit = %d stderr = %q", code, errb.String())
	}
	if !strings.Contains(out.String(), "recovery progress run=r1") {
		t.Fatalf("progress text must name the run, got %q", out.String())
	}
	if !strings.Contains(out.String(), "outcomes: none recorded") {
		t.Fatalf("progress without outcomes must say none, got %q", out.String())
	}

	out.Reset()
	if code := io.RecoveryProgressCmd([]string{"--run", "r1", "--json"}); code != 0 {
		t.Fatalf("progress json exit = %d stderr = %q", code, errb.String())
	}
	var progress progressReport
	if err := json.Unmarshal(out.Bytes(), &progress); err != nil {
		t.Fatalf("progress json must decode: %v %q", err, out.String())
	}
	if progress.RunID != "r1" {
		t.Fatalf("progress json run_id = %q, want r1", progress.RunID)
	}

	out.Reset()
	if code := io.RecoveryOutcomesCmd([]string{"--run", "r1"}); code != 0 {
		t.Fatalf("outcomes text exit = %d stderr = %q", code, errb.String())
	}
	if !strings.Contains(out.String(), "no measured outcomes") {
		t.Fatalf("outcomes without records must say none, got %q", out.String())
	}

	out.Reset()
	if code := io.RecoveryOutcomesCmd([]string{"--run", "r1", "--json"}); code != 0 {
		t.Fatalf("outcomes json exit = %d stderr = %q", code, errb.String())
	}
	var empty []recovery.StrategyOutcome
	if err := json.Unmarshal(out.Bytes(), &empty); err != nil {
		t.Fatalf("outcomes json must decode the empty list: %v %q", err, out.String())
	}

	errb.Reset()
	if code := io.RecoveryOutcomesCmd(nil); code != 2 {
		t.Fatalf("outcomes without run exit = %d, want 2", code)
	}

	errb.Reset()
	if code := io.RecoveryOutcomesCmd([]string{"--run", "r1", "extra"}); code != 2 {
		t.Fatalf("outcomes positional exit = %d, want 2", code)
	}

	errb.Reset()
	if code := io.RecoveryOutcomesCmd([]string{"--bogus"}); code != 2 {
		t.Fatalf("outcomes unknown flag exit = %d, want 2", code)
	}

	out.Reset()
	if code := io.RecoveryOutcomesCmd([]string{"--run", "ghost"}); code != 0 {
		t.Fatalf("outcomes missing run exit = %d, want 0 (a missing file is not an error)", code)
	}
	if !strings.Contains(out.String(), "no measured outcomes") {
		t.Fatalf("outcomes missing run must say none, got %q", out.String())
	}

	badPath, err := recovery.OutcomesPath(dir, "bad")
	if err != nil {
		t.Fatalf("outcomes path: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(badPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badPath, []byte(`{"version":"wrong"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	errb.Reset()
	if code := io.RecoveryOutcomesCmd([]string{"--run", "bad"}); code != 1 {
		t.Fatalf("corrupt outcomes exit = %d, want 1", code)
	}
	if !strings.Contains(errb.String(), "recovery") {
		t.Fatalf("corrupt outcomes must name recovery, got %q", errb.String())
	}

	// One measured outcome covers the branches that read a non-empty history.
	before := recovery.Checkpoint{TaskID: "t1", AgentID: "a1", State: recovery.StateFailed}
	after := recovery.Checkpoint{TaskID: "t1", AgentID: "a1", State: recovery.StateSucceeded}
	outcome, err := recovery.NewStrategyOutcome(recovery.StrategyRetry, before, after, recovery.Circuit{}, recovery.Circuit{}, time.Second, time.Now().UTC())
	if err != nil {
		t.Fatalf("new outcome: %v", err)
	}
	if _, err := recovery.SaveOutcomes(dir, "r1", []recovery.StrategyOutcome{outcome}, time.Now().UTC()); err != nil {
		t.Fatalf("save outcomes: %v", err)
	}

	out.Reset()
	if code := io.RecoveryProgressCmd([]string{"--run", "r1"}); code != 0 {
		t.Fatalf("progress with outcome exit = %d stderr = %q", code, errb.String())
	}
	if !strings.Contains(out.String(), "last measured") {
		t.Fatalf("progress with outcome must show the last measurement, got %q", out.String())
	}

	out.Reset()
	if code := io.RecoveryOutcomesCmd([]string{"--run", "r1"}); code != 0 {
		t.Fatalf("outcomes with record exit = %d stderr = %q", code, errb.String())
	}
	if strings.TrimSpace(out.String()) == "" {
		t.Fatal("outcomes with record must print the delta")
	}

	out.Reset()
	if code := io.RecoveryOutcomesCmd([]string{"--run", "r1", "--json"}); code != 0 {
		t.Fatalf("outcomes with record json exit = %d stderr = %q", code, errb.String())
	}
	var one []recovery.StrategyOutcome
	if err := json.Unmarshal(out.Bytes(), &one); err != nil || len(one) != 1 {
		t.Fatalf("outcomes json must decode one record: %v %q", err, out.String())
	}
}
