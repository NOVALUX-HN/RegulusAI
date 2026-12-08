// HostProbe coverage for the Windows-only branch. The seam (hostOS) keeps
// the production decision untouched while letting a Linux test exercise the
// same paths Windows CI runs. The runner is always stubbed; no process runs.
package execbackend

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestHostProbeForcedWindowsPaths(t *testing.T) {
	old := hostOS
	hostOS = "windows"
	t.Cleanup(func() { hostOS = old })

	// Healthy host: the build succeeds and the built binary runs.
	healthy := func(ctx context.Context, argv []string) (string, error) {
		if len(argv) > 1 && argv[1] == "build" {
			return "built", nil
		}
		return "", nil
	}
	blocked, reason := HostProbe(context.Background(), healthy, "")
	if blocked || !strings.Contains(reason, "executes") {
		t.Fatalf("healthy probe = %v %q, want not blocked and the execution reason", blocked, reason)
	}

	// Blocked host: the build succeeds, the launch carries a policy marker.
	refused := func(ctx context.Context, argv []string) (string, error) {
		if len(argv) > 1 && argv[1] == "build" {
			return "built", nil
		}
		return "Application Control blocked this file", errors.New("launch blocked")
	}
	blocked, reason = HostProbe(context.Background(), refused, "go")
	if !blocked || !strings.Contains(reason, "application-control") {
		t.Fatalf("policy refusal = %v %q, want blocked with the matched marker", blocked, reason)
	}

	// Build failure: inconclusive, never a policy block.
	buildFail := func(ctx context.Context, argv []string) (string, error) {
		return "compile error", errors.New("exit 1")
	}
	blocked, reason = HostProbe(context.Background(), buildFail, "go")
	if blocked || !strings.Contains(reason, "go build failed") {
		t.Fatalf("build failure = %v %q, want inconclusive", blocked, reason)
	}

	// Unrecognised launch failure: inconclusive, never a policy block.
	other := func(ctx context.Context, argv []string) (string, error) {
		if len(argv) > 1 && argv[1] == "build" {
			return "built", nil
		}
		return "boom", errors.New("exit 2")
	}
	blocked, reason = HostProbe(context.Background(), other, "go")
	if blocked || !strings.Contains(reason, "inconclusive") {
		t.Fatalf("unknown failure = %v %q, want inconclusive", blocked, reason)
	}
}
