// Agent Lab container checks: run the evaluated fixture check inside
// a Docker container instead of the bare host. The container carries
// the corpus toolchains (go/node/python3/bash) so checks run jailed:
// no network, only the workdir mounted at /work, cwd /work, and the
// same allowlist-filtered env as the bare path except FIXTURE_DIR
// which always points at /work.
package bench

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"regulus-ai/internal/pxexec"
)

// ErrContainerUnreachable marks a daemon problem (Docker Desktop down,
// WSL integration off, missing socket): infra, never a check failure.
var ErrContainerUnreachable = errors.New("container daemon unreachable")

// containerExecFunc runs the docker CLI; tests stub it so no daemon,
// image or network is ever needed. It reports the combined output and
// the process exit code (-1 when the process never ran).
var containerExecFunc = func(ctx context.Context, name string, args ...string) (string, int, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return string(out), ee.ExitCode(), nil
		}
		return string(out), -1, err
	}
	return string(out), 0, nil
}

// labRunCheckContainer is the injectable seam labEvaluateCheck calls:
// tests replace it (same style as benchLabRunFunc) to prove the hook
// without a daemon.
var labRunCheckContainer = RunCheckContainer

// buildContainerArgs renders the jailed docker invocation: rm after
// run, no network, only the workdir mounted at /work, cwd /work, the
// filtered env passed as --env pairs, then the image and the check.
func buildContainerArgs(image, workdir string, check []string, env []string) []string {
	args := []string{"run", "--rm", "--network", "none",
		"-v", workdir + ":/work", "-w", "/work"}
	for _, kv := range env {
		args = append(args, "--env", kv)
	}
	args = append(args, image)
	args = append(args, check...)
	return args
}

// isContainerUnreachable reports whether docker output (or a launch
// error) means the daemon never answered, as opposed to a check that
// ran and failed. Matching stays narrow: known daemon-down signals
// only, never check output.
func isContainerUnreachable(text string) bool {
	norm := strings.ToLower(text)
	for _, m := range []string{
		"cannot connect to the docker daemon",
		"is the docker daemon running",
		"docker daemon",
		"connection refused",
		"executable file not found",
		"no such file or directory",
		"docker: not found",
		"pipe/docker_engine",
		"permission denied",
	} {
		if strings.Contains(norm, m) {
			return true
		}
	}
	return false
}

// RunCheckContainer runs one fixture check jailed in Docker with the
// caller's context deadline (the same BudgetS/deadline the bare path
// would see: the caller passes its check context through unchanged).
// A daemon problem returns a wrapped ErrContainerUnreachable; a check
// that ran and exited non-zero returns a FAIL pxexec.Result with nil
// error, exactly like a bare pxexec failure.
func RunCheckContainer(ctx context.Context, image, workdir string, check []string, env []string) (pxexec.Result, error) {
	if strings.TrimSpace(image) == "" {
		return pxexec.Result{}, fmt.Errorf("agent lab: container check needs an image")
	}
	if len(check) == 0 {
		return pxexec.Result{}, fmt.Errorf("agent lab: container check needs a command")
	}
	args := buildContainerArgs(image, workdir, check, env)
	combined, exit, err := containerExecFunc(ctx, "docker", args...)
	if err != nil {
		if isContainerUnreachable(combined + " " + err.Error()) {
			return pxexec.Result{}, fmt.Errorf("%w: %s", ErrContainerUnreachable, strings.TrimSpace(combined+" "+err.Error()))
		}
		return pxexec.Result{}, err
	}
	if isContainerUnreachable(combined) && exit != 0 {
		return pxexec.Result{}, fmt.Errorf("%w: %s", ErrContainerUnreachable, strings.TrimSpace(combined))
	}
	res := pxexec.Result{Exit: exit, Combined: combined, Mechanism: "docker"}
	if exit == 0 {
		res.Outcome, res.ErrClass, res.Detail = pxexec.OutcomePass, pxexec.ErrNone, "exit 0"
		return res, nil
	}
	res.Outcome, res.ErrClass = pxexec.OutcomeFail, pxexec.ErrFail
	res.Detail = fmt.Sprintf("exit %d", exit)
	return res, nil
}
