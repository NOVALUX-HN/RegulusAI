// Native `regulus bench lab ralph`: a bounded Ralph-style promise loop
// without backend or bash.
//
// The loop reuses the existing compare path per task: it builds one
// compare arg vector per task exactly like matrix does (evidence
// mapping `--evidence-parent` -> `--evidence-dir <parent>/<TASK>`,
// verbatim `--resume`) and calls BenchLabCompareCmd, so every
// iteration runs the same stateless comparison matrix already runs.
//
// Honesty note (documented, not hidden): real fresh context is per
// separate CLI invocation; in-process each compare is already
// stateless by evidence (same config + same evidence dir skips via
// --resume, anything else reruns), and the loop itself is resumable
// via --evidence-parent + --resume. The promise verdicts below are
// observed in-process through the benchLabCompareFunc seam (an
// observer wrapper that records what compare executed, never
// changing it); when an iteration skips via --resume the verdicts
// are read back from the evidence dir instead.
package cmdx

import (
	"context"
	"flag"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"regulus-ai/internal/bench"
)

// labRalphUsage documents the ralph subcommand.
func labRalphUsage() string {
	return "usage: regulus bench lab ralph --tasks <t1,t2> --agents <a,b> [--model M] [--seed N] [--retries N] [--budget-s N] [--variant V] [--host H] [--evidence-parent DIR] [--resume] [--promise agent:<id>|evaluable] [--max-iters N]"
}

// ralphPromiseMet reports whether one task's results satisfy the
// promise: `agent:X` needs X with a pass verdict on that task,
// `evaluable` needs every result evaluable (pass/fail) on that task.
func ralphPromiseMet(promise, agent string, results []bench.LabResult) bool {
	if len(results) == 0 {
		return false
	}
	if promise == "evaluable" {
		for _, r := range results {
			if r.Verdict != bench.LabPass && r.Verdict != bench.LabFail {
				return false
			}
		}
		return true
	}
	for _, r := range results {
		if r.AgentID == agent && r.Verdict == bench.LabPass {
			return true
		}
	}
	return false
}

// ralphTaskResults returns the freshest verdicts for one task: the
// comparison the last BenchLabCompareCmd call executed (observed
// through the seam wrapper), or — when that call skipped via --resume
// without executing — the stored evidence results. Anything else
// (compare error, missing evidence) reports no results, which never
// satisfies a promise.
func ralphTaskResults(id string, last map[string]bench.LabComparison, evidenceParent string) []bench.LabResult {
	if cmp, ok := last[id]; ok {
		return cmp.Results
	}
	if evidenceParent != "" {
		_, _, _, results, err := bench.ReadLabEvidence(filepath.Join(evidenceParent, id))
		if err == nil {
			return results
		}
	}
	return nil
}

// BenchLabRalphCmd implements `regulus bench lab ralph`.
func (io IO) BenchLabRalphCmd(args []string) int {
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(io.Stdout, labRalphUsage())
		return 0
	}
	fs := flag.NewFlagSet("bench lab ralph", flag.ContinueOnError)
	fs.SetOutput(io.Stderr)
	tasks := fs.String("tasks", "", "comma-separated fixture task ids (required, never the full corpus)")
	agents := fs.String("agents", "", "comma-separated registered agents (compare, at least two)")
	model := fs.String("model", "", "model for the headless host (host default when empty)")
	seed := fs.Int64("seed", 0, "replay seed (default: the splits seed)")
	retries := fs.Int("retries", 0, "transient host-infra retries (0..5)")
	budget := fs.Int("budget-s", 0, "per-execution timeout in seconds (0 = task default, only lowers)")
	variant := fs.String("variant", "", "variant label recorded on outcomes (default lab)")
	host := fs.String("host", "", "headless host override (default: the agent registry host)")
	evidenceParent := fs.String("evidence-parent", "", "parent directory holding one <TASK> evidence dir per task")
	resume := fs.Bool("resume", false, "skip tasks whose evidence dir already holds matching evaluable evidence")
	promise := fs.String("promise", "evaluable", "completion promise: agent:<id> (that agent passes) or evaluable (every result pass/fail)")
	maxIters := fs.Int("max-iters", 3, "maximum loop iterations (>=1)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(io.Stderr, labRalphUsage())
		return 2
	}
	hasSeed, hasRetries, hasBudget := false, false, false
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "seed":
			hasSeed = true
		case "retries":
			hasRetries = true
		case "budget-s":
			hasBudget = true
		}
	})
	taskIDs := splitList(*tasks)
	if len(taskIDs) == 0 {
		fmt.Fprintln(io.Stderr, "bench lab ralph: --tasks is required (comma-separated task ids)")
		fmt.Fprintln(io.Stderr, labRalphUsage())
		return 2
	}
	agentIDs := splitList(*agents)
	if len(agentIDs) < 2 {
		fmt.Fprintln(io.Stderr, "bench lab ralph: --agents is required (at least two agents)")
		fmt.Fprintln(io.Stderr, labRalphUsage())
		return 2
	}
	promiseAgent := ""
	if *promise == "evaluable" {
		// Default completion promise: every result evaluable.
	} else if id, ok := strings.CutPrefix(*promise, "agent:"); ok && id != "" {
		known := false
		for _, a := range agentIDs {
			if a == id {
				known = true
				break
			}
		}
		if !known {
			fmt.Fprintf(io.Stderr, "bench lab ralph: unknown agent %q in --promise (not in --agents)\n", id)
			return 2
		}
		promiseAgent = id
	} else {
		fmt.Fprintf(io.Stderr, "bench lab ralph: invalid --promise %q (want agent:<id> or evaluable)\n", *promise)
		return 2
	}
	if *maxIters < 1 {
		fmt.Fprintf(io.Stderr, "bench lab ralph: invalid --max-iters %d (want >= 1)\n", *maxIters)
		return 2
	}
	corpus := bench.AgentCorpus()
	byID := make(map[string]bool, len(corpus))
	for _, t := range corpus {
		byID[t.ID] = true
	}
	for _, id := range taskIDs {
		if !byID[id] {
			fmt.Fprintf(io.Stderr, "bench lab: unknown task %q\n", id)
			return 2
		}
	}
	// Observe (never alter) what each compare executes: the wrapper
	// records the seam result per task so the promise can be evaluated
	// without changing the compare path or touching internal/bench.
	orig := benchLabCompareFunc
	last := make(map[string]bench.LabComparison)
	benchLabCompareFunc = func(ctx context.Context, cs []bench.LabContestant, task bench.AgentTask, split string, cfg bench.LabConfig, dir string) (bench.LabComparison, error) {
		cmp, err := orig(ctx, cs, task, split, cfg, dir)
		if err == nil {
			last[task.ID] = cmp
		}
		return cmp, err
	}
	defer func() { benchLabCompareFunc = orig }()
	pending := append([]string(nil), taskIDs...)
	iters := 0
	for len(pending) > 0 && iters < *maxIters {
		iters++
		last = make(map[string]bench.LabComparison)
		var still []string
		for _, id := range pending {
			cargs := []string{"--agents", *agents, "--task", id}
			if *model != "" {
				cargs = append(cargs, "--model", *model)
			}
			if hasSeed {
				cargs = append(cargs, "--seed", strconv.FormatInt(*seed, 10))
			}
			if hasRetries {
				cargs = append(cargs, "--retries", strconv.Itoa(*retries))
			}
			if hasBudget {
				cargs = append(cargs, "--budget-s", strconv.Itoa(*budget))
			}
			if *variant != "" {
				cargs = append(cargs, "--variant", *variant)
			}
			if *host != "" {
				cargs = append(cargs, "--host", *host)
			}
			if *evidenceParent != "" {
				cargs = append(cargs, "--evidence-dir", filepath.Join(*evidenceParent, id))
			}
			if *resume {
				cargs = append(cargs, "--resume")
			}
			// The exit code is informational (compare already prints
			// its own verdict lines); the promise decides pending.
			_ = io.BenchLabCompareCmd(cargs)
			if !ralphPromiseMet(*promise, promiseAgent, ralphTaskResults(id, last, *evidenceParent)) {
				still = append(still, id)
			}
		}
		pending = still
		fmt.Fprintf(io.Stdout, "ralph iter %d: %d/%d promise-met\n", iters, len(taskIDs)-len(pending), len(taskIDs))
	}
	if len(pending) == 0 {
		fmt.Fprintf(io.Stdout, "ralph DONE promise met (%d)\n", iters)
		return 0
	}
	fmt.Fprintf(io.Stdout, "ralph STOPPED promise unmet after %d iters (%s)\n", iters, strings.Join(pending, ","))
	return 1
}
