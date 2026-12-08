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
	"os"
	"os/exec"
	"strings"

	"regulus-ai/internal/executil"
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
	executil.HideWindow(cmd)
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

// labGetenv reads the process environment; tests stub it to drive
// WSL detection and docker binary resolution without touching the
// real environment.
var labGetenv = os.Getenv

// labReadProcVersion reads /proc/version for WSL detection; tests
// stub it so detection stays deterministic on any host.
var labReadProcVersion = func() (string, error) {
	b, err := os.ReadFile("/proc/version")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// isWSLLab reports whether the lab itself runs inside WSL: the distro
// marker wins, otherwise the kernel release string decides. It is a
// var so container tests can force either side without a real WSL.
var isWSLLab = func() bool {
	if labGetenv("WSL_DISTRO_NAME") != "" {
		return true
	}
	v, err := labReadProcVersion()
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(v), "microsoft")
}

// labDockerLookPath finds docker on PATH; tests stub it.
var labDockerLookPath = exec.LookPath

// labCmdExe runs a host command and returns its combined output;
// the default shells out for real, tests stub it so no cmd.exe ever
// runs under test.
var labCmdExe = func(argv ...string) (string, error) {
	if len(argv) == 0 {
		return "", fmt.Errorf("agent lab: empty command")
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	executil.HideWindow(cmd)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// labWslPath converts a Windows path to its WSL form via wslpath;
// tests stub it.
var labWslPath = func(win string) (string, error) {
	cmd := exec.Command("wslpath", "-u", win)
	executil.HideWindow(cmd)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// labGetuid/labGetgid feed the docker --user flag; tests stub them
// for deterministic args.
var labGetuid = os.Getuid
var labGetgid = os.Getgid

// labWindowsWorkParent resolves the Windows Temp directory as seen
// from WSL (via cmd.exe plus wslpath); tests stub it so no Windows
// host is needed.
var labWindowsWorkParent = func() (string, error) {
	out, err := labCmdExe("cmd.exe", "/c", "echo", "%TEMP%")
	if err != nil {
		return "", fmt.Errorf("agent lab: cannot read %%TEMP%%: %w", err)
	}
	win := strings.TrimSpace(out)
	if win == "" {
		return "", fmt.Errorf("agent lab: empty %%TEMP%% from cmd.exe")
	}
	conv, err := labWslPath(win)
	if err != nil {
		return "", fmt.Errorf("agent lab: cannot convert %%TEMP%% %q: %w", win, err)
	}
	conv = strings.TrimSpace(conv)
	if conv == "" {
		return "", fmt.Errorf("agent lab: empty wslpath for %%TEMP%% %q", win)
	}
	return conv, nil
}

// resolveLabDockerBin locates the docker CLI: REGULUS_DOCKER_BIN wins,
// then docker on PATH, then (under WSL) the Windows docker.exe found
// via cmd.exe converted with wslpath. Nothing found means the daemon
// is unreachable from here, with an actionable hint.
func resolveLabDockerBin() (string, error) {
	if v := strings.TrimSpace(labGetenv("REGULUS_DOCKER_BIN")); v != "" {
		return v, nil
	}
	if p, err := labDockerLookPath("docker"); err == nil && strings.TrimSpace(p) != "" {
		return strings.TrimSpace(p), nil
	}
	if isWSLLab() {
		out, err := labCmdExe("cmd.exe", "/c", "where", "docker")
		if err == nil {
			first := strings.TrimSpace(strings.Split(strings.ReplaceAll(out, "\r", "\n"), "\n")[0])
			if first != "" {
				if conv, cerr := labWslPath(first); cerr == nil && strings.TrimSpace(conv) != "" {
					return strings.TrimSpace(conv), nil
				}
			}
		}
	}
	return "", fmt.Errorf("%w: docker CLI not found (start Docker Desktop; to use the CLI inside WSL, enable WSL integration)", ErrContainerUnreachable)
}

// containerMountSource translates a WSL workdir into the Windows path
// Docker Desktop expects: /mnt/<letter>/rest becomes <LETTER>:/rest
// so the bind mount lands on the same files. Anything else (bare
// Linux, already-Windows paths) passes through unchanged.
func containerMountSource(workdir string) string {
	if !isWSLLab() {
		return workdir
	}
	if len(workdir) >= 8 && strings.HasPrefix(workdir, "/mnt/") {
		letter := workdir[5]
		if ((letter >= 'a' && letter <= 'z') || (letter >= 'A' && letter <= 'Z')) && workdir[6] == '/' {
			rest := workdir[7:]
			up := strings.ToUpper(string([]byte{letter}))
			if rest == "" {
				return up + ":/"
			}
			return up + ":/" + rest
		}
	}
	return workdir
}

// labContainerEnv builds the jailed check environment inside the
// container: FIXTURE_DIR always points at /work and the Go caches are
// remapped under /tmp so writes stay inside the container. The rest
// keeps the labChildEnv shape minus the remapped keys.
func labContainerEnv(runID, session string) []string {
	base := labChildEnv(nil)
	remapped := map[string]bool{
		"FIXTURE_DIR": true, "GOCACHE": true, "GOMODCACHE": true,
		"GOPATH": true, "GOTMPDIR": true, "HOME": true,
		"GOTOOLCHAIN": true, "GOPROXY": true,
		"LAB_RUN_ID": true, "LAB_SESSION": true,
	}
	out := make([]string, 0, len(base)+10)
	for _, kv := range base {
		if i := strings.IndexByte(kv, '='); i > 0 {
			if remapped[kv[:i]] {
				continue
			}
		}
		out = append(out, kv)
	}
	return append(out,
		"FIXTURE_DIR=/work",
		"GOCACHE=/tmp/gocache",
		"GOMODCACHE=/tmp/gomodcache",
		"GOPATH=/tmp/gopath",
		"GOTMPDIR=/tmp/build",
		"HOME=/tmp",
		"GOTOOLCHAIN=local",
		"GOPROXY=off",
		"LAB_RUN_ID="+runID,
		"LAB_SESSION="+session,
	)
}

// buildContainerArgs renders the jailed docker invocation: rm after
// run, no network, same uid/gid so mounted files keep ownership,
// only the workdir mounted at /work, cwd /work, the filtered env
// passed as --env pairs, then the image and the check.
func buildContainerArgs(image, workdir string, check []string, env []string) []string {
	args := []string{"run", "--rm", "--network", "none",
		"--user", fmt.Sprintf("%d:%d", labGetuid(), labGetgid()),
		"-v", containerMountSource(workdir) + ":/work", "-w", "/work"}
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
	bin, err := resolveLabDockerBin()
	if err != nil {
		return pxexec.Result{}, err
	}
	args := buildContainerArgs(image, workdir, check, env)
	combined, exit, err := containerExecFunc(ctx, bin, args...)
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
