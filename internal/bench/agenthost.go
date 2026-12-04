// Headless opencode runner (NOV-68): executes one agent-task prompt
// with `opencode run --format json` inside the fixture repo. Output
// is parsed defensively line by line; token fields are picked up only
// when the host exposes them, otherwise usage stays unknown (NOV-62).
// Quota/auth failures are infra, never pass and never fail the task:
// the check decides pass/fail only after the agent ran.
package bench

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os/exec"
	"strings"
	"time"

	"regulus-ai/internal/pxexec"
	"regulus-ai/internal/trace"
)

// OpenCodeRunner runs prompts with the local opencode CLI.
type OpenCodeRunner struct {
	Bin string
}

// DefaultOpenCodeRunner locates the opencode binary.
func DefaultOpenCodeRunner() (OpenCodeRunner, error) {
	p, err := exec.LookPath("opencode")
	if err != nil {
		return OpenCodeRunner{}, ErrNoAgent{Reason: "opencode not on PATH"}
	}
	return OpenCodeRunner{Bin: p}, nil
}

// Run executes the prompt headless and returns raw output plus any
// host-exposed usage. A missing/unusable host is infra; only the
// hidden check decides pass/fail.
func (r OpenCodeRunner) Run(ctx context.Context, workdir, prompt, model string) (string, trace.HostUsage, error) {
	var usage trace.HostUsage
	args := []string{"run", "--format", "json"}
	if model != "" {
		args = append(args, "--model", model)
	}
	args = append(args, prompt)
	res := pxexec.Run(ctx, pxexec.Spec{
		Name: r.Bin, Args: args, Dir: workdir, MaxOutput: 256 * 1024,
	})
	start := time.Now()
	_ = start
	raw := res.Combined
	usage = scanOpenCodeUsage(raw)
	if res.Outcome == pxexec.OutcomePass {
		return raw, usage, nil
	}
	if ctx.Err() == context.DeadlineExceeded {
		return raw, usage, ctx.Err()
	}
	if strings.Contains(raw, "402") || strings.Contains(raw, "quota") || strings.Contains(raw, "Insufficient balance") {
		return raw, usage, fmt.Errorf("host unavailable (quota/auth): agent did not run")
	}
	if res.ErrClass == pxexec.ErrFail {
		return raw, usage, fmt.Errorf("host run failed: exit status %d", res.Exit)
	}
	return raw, usage, fmt.Errorf("host run failed: %s", res.Detail)
}

// scanOpenCodeUsage defensively extracts token counts from opencode
// --format json lines. Unknown shapes yield zero usage (unknown), and
// nothing is executed: JSON only. Reasoning folds into output
// (OpenAI accounting: completions include reasoning); cache read/write
// map to the matching HostUsage fields. Two shapes: legacy top-level
// usage (last wins, pinned) and step-finish part.tokens (per step,
// summed — that is the run total).
func scanOpenCodeUsage(raw string) (u trace.HostUsage) {
	u.Source = trace.SourceUnknown
	var stepIn, stepOut, stepCacheR, stepCacheW int64
	sawStep := false
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !strings.HasPrefix(line, "{") {
			continue
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(line), &doc); err != nil {
			continue
		}
		u.Host = "opencode"
		if v := numAt(doc, "usage", "inputTokens"); v > 0 {
			u.InputTokens = v
		}
		if v := numAt(doc, "usage", "outputTokens"); v > 0 {
			u.OutputTokens = v
		}
		if v := numAt(doc, "tokens", "input"); v > 0 {
			u.InputTokens = v
		}
		if out, rs := numAt(doc, "tokens", "output"), numAt(doc, "tokens", "reasoning"); out+rs > 0 {
			u.OutputTokens = out + rs
		}
		if v := numAt(doc, "tokens", "cache", "read"); v > 0 {
			u.CacheRead = v
		}
		if v := numAt(doc, "tokens", "cache", "write"); v > 0 {
			u.CacheWrite = v
		}
		if v := numAt(doc, "part", "tokens", "input"); v > 0 {
			stepIn += v
			sawStep = true
		}
		if out, rs := numAt(doc, "part", "tokens", "output"), numAt(doc, "part", "tokens", "reasoning"); out+rs > 0 {
			stepOut += out + rs
			sawStep = true
		}
		if v := numAt(doc, "part", "tokens", "cache", "read"); v > 0 {
			stepCacheR += v
			sawStep = true
		}
		if v := numAt(doc, "part", "tokens", "cache", "write"); v > 0 {
			stepCacheW += v
			sawStep = true
		}
		if m, ok := doc["model"].(string); ok && m != "" {
			u.Model = m
		}
	}
	if sawStep {
		u.InputTokens, u.OutputTokens, u.CacheRead, u.CacheWrite = stepIn, stepOut, stepCacheR, stepCacheW
	}
	if u.InputTokens > 0 || u.OutputTokens > 0 {
		u.Source = trace.SourceMeasuredHost
	}
	return u
}

// ContainerHostAuthDst is the read-only path inside the host
// container where the opencode auth.json lands: the jailed host
// authenticates exactly like the bare host, from a bind mount the
// operator points at with REGULUS_LAB_AUTH_MOUNT.
const ContainerHostAuthDst = "/home/agent/.local/share/opencode/auth.json"

// ContainerHostRunner runs headless opencode prompts jailed in Docker
// instead of on the bare host: same image as container checks, only
// the workdir mounted at /work, the auth file read-only, the jailed
// env (FIXTURE_DIR=/work, HOME=/tmp, caches under /tmp) and the same
// uid/gid so mounted files keep ownership. It implements
// HeadlessAgent so labRunHost swaps it in when cfg.ContainerHost is
// set; the bare OpenCodeRunner above stays untouched.
type ContainerHostRunner struct {
	Image   string
	RunID   string
	Session string
}

// Run implements HeadlessAgent inside the container.
func (r ContainerHostRunner) Run(ctx context.Context, workdir, prompt, model string) (string, trace.HostUsage, error) {
	return RunHostContainer(ctx, r.Image, workdir, prompt, model, r.RunID, r.Session)
}

// labHostAuthMount resolves the host auth.json path from
// REGULUS_LAB_AUTH_MOUNT. Empty/missing refuses with an actionable
// error: the jailed host cannot authenticate, and silently running
// bare would pretend the sandbox held.
func labHostAuthMount() (string, error) {
	src := strings.TrimSpace(labGetenv("REGULUS_LAB_AUTH_MOUNT"))
	if src == "" {
		return "", fmt.Errorf("agent lab: --container-host needs REGULUS_LAB_AUTH_MOUNT pointing at the host opencode auth.json to mount read-only at %s", ContainerHostAuthDst)
	}
	return src, nil
}

// buildHostContainerArgs renders the jailed host invocation: rm after
// run, same uid/gid so mounted files keep ownership, ONLY the
// workdir mounted at /work (reusing the WSL->Windows translation so
// Docker Desktop sees the same files), cwd /work, the auth.json
// mounted read-only, the filtered env passed as --env pairs, then
// the image and the host command.
//
// NOTE: unlike checks, the host keeps the default (bridged) network
// so it can reach the model API: no --network none here. A tighter
// egress allowlist for host traffic is future work.
func buildHostContainerArgs(image, workdir string, hostCmd []string, env []string) ([]string, error) {
	auth, err := labHostAuthMount()
	if err != nil {
		return nil, err
	}
	args := []string{"run", "--rm",
		"--user", fmt.Sprintf("%d:%d", labGetuid(), labGetgid()),
		"-v", containerMountSource(workdir) + ":/work", "-w", "/work",
		"-v", containerMountSource(auth) + ":" + ContainerHostAuthDst + ":ro"}
	for _, kv := range env {
		args = append(args, "--env", kv)
	}
	args = append(args, image)
	return append(args, hostCmd...), nil
}

// RunHostContainer executes one headless opencode prompt jailed in
// Docker with the caller's context deadline (the same
// BudgetS/deadline the bare path would see: the caller passes its
// host context through unchanged). Host output is parsed exactly
// like the bare runner (scanOpenCodeUsage); quota/auth failures stay
// infra, never a verdict on the task. A daemon problem returns a
// wrapped ErrContainerUnreachable; any other non-zero exit is a host
// failure with the raw output kept.
func RunHostContainer(ctx context.Context, image, workdir, prompt, model, runID, session string) (string, trace.HostUsage, error) {
	var usage trace.HostUsage
	if strings.TrimSpace(image) == "" {
		return "", usage, fmt.Errorf("agent lab: container host needs an image")
	}
	bin, err := resolveLabDockerBin()
	if err != nil {
		return "", usage, err
	}
	hostArgs := []string{"opencode", "run", "--format", "json"}
	if model != "" {
		hostArgs = append(hostArgs, "--model", model)
	}
	hostArgs = append(hostArgs, prompt)
	args, err := buildHostContainerArgs(image, workdir, hostArgs, labContainerEnv(runID, session))
	if err != nil {
		return "", usage, err
	}
	combined, exit, err := containerExecFunc(ctx, bin, args...)
	usage = scanOpenCodeUsage(combined)
	if err != nil {
		if isContainerUnreachable(combined + " " + err.Error()) {
			return combined, usage, fmt.Errorf("%w: %s", ErrContainerUnreachable, strings.TrimSpace(combined+" "+err.Error()))
		}
		return combined, usage, err
	}
	if isContainerUnreachable(combined) && exit != 0 {
		return combined, usage, fmt.Errorf("%w: %s", ErrContainerUnreachable, strings.TrimSpace(combined))
	}
	if exit == 0 {
		return combined, usage, nil
	}
	if ctx.Err() == context.DeadlineExceeded {
		return combined, usage, ctx.Err()
	}
	if strings.Contains(combined, "402") || strings.Contains(combined, "quota") || strings.Contains(combined, "Insufficient balance") {
		return combined, usage, fmt.Errorf("host unavailable (quota/auth): agent did not run")
	}
	return combined, usage, fmt.Errorf("host run failed: exit status %d", exit)
}

func numAt(doc map[string]any, keys ...string) int64 {
	var cur any = doc
	for _, k := range keys {
		m, ok := cur.(map[string]any)
		if !ok {
			return 0
		}
		cur = m[k]
	}
	switch v := cur.(type) {
	case float64:
		// Like mcpInt: fractional counts are refused, never truncated
		// into a quieter number.
		if v == math.Trunc(v) && v > 0 && v < 1e12 {
			return int64(v)
		}
	}
	return 0
}
