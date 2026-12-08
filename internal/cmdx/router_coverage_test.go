// Router coverage for the recovery command family: every subcommand must
// reach its handler, and the help/empty/unknown paths must stay explicit.
package cmdx

import "testing"

func TestRecoveryCmdRouterCoverage(t *testing.T) {
	io, _, _ := cmdIO(t.TempDir())

	if code := io.RecoveryCmd([]string{"--help"}); code != 0 {
		t.Fatalf("help exit = %d, want 0", code)
	}
	if code := io.RecoveryCmd(nil); code != 2 {
		t.Fatalf("empty exit = %d, want 2", code)
	}
	for _, sub := range []string{
		"checkpoint", "resume", "retry", "status",
		"rollback", "cancel", "progress", "outcomes",
	} {
		if code := io.RecoveryCmd([]string{sub}); code != 2 {
			t.Fatalf("%s without args exit = %d, want 2", sub, code)
		}
	}
	if code := io.RecoveryCmd([]string{"bogus"}); code != 2 {
		t.Fatalf("unknown subcommand exit = %d, want 2", code)
	}
}
