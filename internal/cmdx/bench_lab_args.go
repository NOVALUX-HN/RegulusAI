package cmdx

import (
	"path/filepath"
	"strconv"
)

// labCompareArgsOptions carries the compare flags matrix and ralph forward.
// has* fields preserve the exact CLI shape: an unset flag is not emitted,
// even when its value equals the zero value.
type labCompareArgsOptions struct {
	Agents         string
	Task           string
	Model          string
	Seed           int64
	HasSeed        bool
	Retries        int
	HasRetries     bool
	Budget         int
	HasBudget      bool
	Variant        string
	Host           string
	EvidenceParent string
	Resume         bool
}

// labCompareArgs builds the per-task argument vector both lab loops call.
// Kept in one place so matrix and ralph cannot drift in flag spelling or
// evidence-dir mapping.
func labCompareArgs(o labCompareArgsOptions) []string {
	args := []string{"--agents", o.Agents, "--task", o.Task}
	if o.Model != "" {
		args = append(args, "--model", o.Model)
	}
	if o.HasSeed {
		args = append(args, "--seed", strconv.FormatInt(o.Seed, 10))
	}
	if o.HasRetries {
		args = append(args, "--retries", strconv.Itoa(o.Retries))
	}
	if o.HasBudget {
		args = append(args, "--budget-s", strconv.Itoa(o.Budget))
	}
	if o.Variant != "" {
		args = append(args, "--variant", o.Variant)
	}
	if o.Host != "" {
		args = append(args, "--host", o.Host)
	}
	if o.EvidenceParent != "" {
		args = append(args, "--evidence-dir", filepath.Join(o.EvidenceParent, o.Task))
	}
	if o.Resume {
		args = append(args, "--resume")
	}
	return args
}
