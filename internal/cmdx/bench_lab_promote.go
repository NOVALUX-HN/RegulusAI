// Promotion gate over fabricated lab evidence (T4): `regulus bench lab
// promote` counts per-agent holdout passes across per-task evidence
// dirs without running any backend. Fail-closed: any unreadable task
// dir fails instead of promoting on partial evidence.
package cmdx

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"regulus-ai/internal/bench"
)

// benchLabPromoteUsage is the exact usage line the parent wires into
// labUsage() alongside the other lab subcommands.
const benchLabPromoteUsage = "usage: regulus bench lab promote --evidence-parent <dir> --holdout-tasks <t1,t2> --agents <a,b> [--min-holdout-pass N]"

// labPromotePassed reports whether one stored result counts as a pass:
// the top-level verdict wins, falling back to the outcome status when
// the stored shape carries no verdict. Both "pass" and "succeeded"
// spellings count, whichever the stored type uses.
func labPromotePassed(r bench.LabResult) bool {
	v := r.Verdict
	if v == "" {
		v = r.Outcome.Status
	}
	return v == bench.LabPass || v == "succeeded"
}

// dedupeStrings drops duplicates preserving first-seen order so the
// gate table stays stable regardless of repeated flags.
func dedupeStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// BenchLabPromoteCheckCmd implements `regulus bench lab promote`: it
// reads every task subdir <parent>/<TASK> as lab evidence, splits
// tasks into holdout (listed in --holdout-tasks) vs exploration (the
// rest), and prints one `agent | holdout p/t | exploration p/t` row
// per requested agent. PASS (0) when every requested agent holds at
// least --min-holdout-pass holdout passes, FAIL (1) otherwise, naming
// each short agent. Exit 2 marks invalid flags or empty lists; exit 1
// marks missing, empty or unreadable evidence (fail closed).
func (io IO) BenchLabPromoteCheckCmd(args []string) int {
	fs := flag.NewFlagSet("bench lab promote", flag.ContinueOnError)
	fs.SetOutput(io.Stderr)
	parent := fs.String("evidence-parent", "", "directory holding one lab evidence subdir per task (required)")
	holdouts := fs.String("holdout-tasks", "", "comma-separated holdout task ids (required)")
	agents := fs.String("agents", "", "comma-separated agents to gate (required, at least one)")
	min := fs.Int("min-holdout-pass", 8, "minimum holdout passes every requested agent must hold")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(io.Stderr, benchLabPromoteUsage)
		return 2
	}
	holdoutList := splitList(*holdouts)
	agentList := dedupeStrings(splitList(*agents))
	if strings.TrimSpace(*parent) == "" || len(holdoutList) == 0 || len(agentList) == 0 {
		fmt.Fprintln(io.Stderr, benchLabPromoteUsage)
		return 2
	}
	if *min < 0 {
		fmt.Fprintf(io.Stderr, "bench lab promote: --min-holdout-pass must not be negative\n")
		return 2
	}
	entries, err := os.ReadDir(*parent)
	if err != nil {
		fmt.Fprintf(io.Stderr, "bench lab promote: cannot read evidence parent %q: %v\n", *parent, err)
		return 1
	}
	var tasks []string
	for _, e := range entries {
		if e.IsDir() {
			tasks = append(tasks, e.Name())
		}
	}
	sort.Strings(tasks)
	if len(tasks) == 0 {
		fmt.Fprintf(io.Stderr, "bench lab promote: no task evidence under %q (fail closed)\n", *parent)
		return 1
	}
	holdout := map[string]bool{}
	for _, h := range holdoutList {
		holdout[h] = true
	}
	// passed[agent][task] records the tasks where the agent holds at
	// least one passing result; totals count every evidence dir read.
	passed := map[string]map[string]bool{}
	for _, a := range agentList {
		passed[a] = map[string]bool{}
	}
	var holdoutTasks, explorationTasks int
	for _, task := range tasks {
		_, _, _, results, err := bench.ReadLabEvidence(filepath.Join(*parent, task))
		if err != nil {
			fmt.Fprintf(io.Stderr, "bench lab promote: unreadable task evidence %q: %v\n", task, err)
			return 1
		}
		if holdout[task] {
			holdoutTasks++
		} else {
			explorationTasks++
		}
		for _, r := range results {
			if _, ok := passed[r.AgentID]; !ok || !labPromotePassed(r) {
				continue
			}
			passed[r.AgentID][task] = true
		}
	}
	count := func(tasks map[string]bool, wantHoldout bool) int {
		n := 0
		for t := range tasks {
			if holdout[t] == wantHoldout {
				n++
			}
		}
		return n
	}
	fmt.Fprintf(io.Stdout, "lab promote: evidence %s (%d holdout, %d exploration task(s), min holdout passes %d)\n",
		*parent, holdoutTasks, explorationTasks, *min)
	fmt.Fprintln(io.Stdout, "agent | holdout p/t | exploration p/t")
	var short []string
	for _, a := range agentList {
		hp, ep := count(passed[a], true), count(passed[a], false)
		fmt.Fprintf(io.Stdout, "%s | %d/%d | %d/%d\n", a, hp, holdoutTasks, ep, explorationTasks)
		if hp < *min {
			short = append(short, fmt.Sprintf("lab promote FAIL: %s holds %d/%d holdout passes (need >= %d)", a, hp, holdoutTasks, *min))
		}
	}
	if len(short) > 0 {
		for _, line := range short {
			fmt.Fprintln(io.Stdout, line)
		}
		return 1
	}
	fmt.Fprintf(io.Stdout, "lab promote PASS: every requested agent holds >= %d holdout passes\n", *min)
	return 0
}
