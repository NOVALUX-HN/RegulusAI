// Native `regulus bench lab matrix`: resumable per-task matrices
// without bash loops.
//
// The matrix reuses the existing compare path per task: it validates
// every task against the corpus first, then builds one compare arg
// vector per task and calls BenchLabCompareCmd with
// evidence-dir=<parent>/<TASK>. The existing --resume flag propagates
// verbatim, so tasks with matching evaluable evidence skip
// themselves; without --evidence-parent and --resume everything runs
// again.
package cmdx

import (
	"flag"
	"fmt"

	"regulus-ai/internal/bench"
)

// labMatrixUsage documents the matrix subcommand.
func labMatrixUsage() string {
	return "usage: regulus bench lab matrix --tasks <t1,t2> --agents <a,b> [--model M] [--seed N] [--retries N] [--budget-s N] [--variant V] [--host H] [--evidence-parent DIR] [--resume] [--container] [--container-image IMG] [--container-host]"
}

// BenchLabMatrixCmd implements `regulus bench lab matrix`.
func (io IO) BenchLabMatrixCmd(args []string) int {
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(io.Stdout, labMatrixUsage())
		return 0
	}
	fs := flag.NewFlagSet("bench lab matrix", flag.ContinueOnError)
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
	container := fs.Bool("container", false, "run the fixture check jailed in Docker (image from --container-image)")
	containerImage := fs.String("container-image", "", "check image for --container")
	containerHost := fs.Bool("container-host", false, "run the headless host jailed in Docker (image from --container-image)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(io.Stderr, labMatrixUsage())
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
		fmt.Fprintln(io.Stderr, "bench lab matrix: --tasks is required (comma-separated task ids)")
		fmt.Fprintln(io.Stderr, labMatrixUsage())
		return 2
	}
	if len(splitList(*agents)) == 0 {
		fmt.Fprintln(io.Stderr, "bench lab matrix: --agents is required (at least two agents)")
		fmt.Fprintln(io.Stderr, labMatrixUsage())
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
	failed := false
	for _, id := range taskIDs {
		cargs := labCompareArgs(labCompareArgsOptions{
			Agents: *agents, Task: id, Model: *model,
			Seed: *seed, HasSeed: hasSeed,
			Retries: *retries, HasRetries: hasRetries,
			Budget: *budget, HasBudget: hasBudget,
			Variant: *variant, Host: *host,
			EvidenceParent: *evidenceParent, Resume: *resume,
		})
		if *container {
			cargs = append(cargs, "--container")
		}
		if *containerImage != "" {
			cargs = append(cargs, "--container-image", *containerImage)
		}
		if *containerHost {
			cargs = append(cargs, "--container-host")
		}
		code := io.BenchLabCompareCmd(cargs)
		fmt.Fprintf(io.Stdout, "matrix %s: exit %d\n", id, code)
		if code != 0 {
			failed = true
		}
	}
	if failed {
		return 1
	}
	return 0
}
