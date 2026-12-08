package bench

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// labOutcomeManifest builds the shared evidence manifest for Lab
// results: the outcomes stay the suite shape (sha-verified by the
// existing reader); the Lab report rides alongside.
func labOutcomeManifest(cfg LabConfig, results []LabResult, gitHead, startedAt string) AgentRunManifest {
	model, host := cfg.Model, cfg.Host
	if len(results) > 0 {
		if h, ok := results[0].Metadata["host"].(string); ok && host == "" {
			host = h
		}
		if model == "" {
			if m, ok := results[0].Metadata["model"].(string); ok {
				model = m
			}
		}
	}
	seeds := make([]int64, 0, len(results))
	for _, r := range results {
		seeds = append(seeds, r.Seed)
	}
	sort.Slice(seeds, func(i, j int) bool { return seeds[i] < seeds[j] })
	return AgentRunManifest{
		SuiteVersion: AgentSuiteVersion, Model: model, Host: host,
		Variant: labVariant(cfg), Reps: 1, Split: results[0].Split,
		Seeds: seeds, GitHead: gitHead, StartedAt: startedAt,
	}
}

func labVariant(cfg LabConfig) string {
	if cfg.Variant != "" {
		return cfg.Variant
	}
	return LabVersion
}

// Lab evidence filenames inside an evidence dir: the shared outcomes
// pair plus the Lab config and full per-execution reports.
const (
	LabConfigFile  = "config.json"
	LabReportsFile = "reports.json"
)

// WriteLabEvidence stores one Lab run: shared outcomes+manifest
// (tamper-evident, read by the existing verifier) plus the replayable
// config and the full per-execution reports. A new run uses a new
// directory.
func WriteLabEvidence(dir string, cfg LabConfig, results []LabResult, gitHead, startedAt string) (string, error) {
	if len(results) == 0 {
		return "", fmt.Errorf("agent lab: no results to store")
	}
	var outcomes []AgentOutcome
	for _, r := range results {
		outcomes = append(outcomes, r.Outcome)
	}
	stamped := cfg
	stamped.LabVersion = LabVersion
	stamped.SuiteVersion = AgentSuiteVersion
	rawCfg, err := json.MarshalIndent(stamped, "", "  ")
	if err != nil {
		return "", err
	}
	rawRep, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, LabConfigFile), append(rawCfg, '\n'), 0o644); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, LabReportsFile), append(rawRep, '\n'), 0o644); err != nil {
		return "", err
	}
	return WriteAgentEvidence(dir, outcomes, labOutcomeManifest(cfg, results, gitHead, startedAt))
}

// ReadLabEvidence loads one Lab evidence dir: the shared
// outcomes+manifest first (sha-verified, tamper fails closed), then
// the config and reports strictly from those files — reports are
// never hand-written.
func ReadLabEvidence(dir string) (LabConfig, AgentRunManifest, []AgentOutcome, []LabResult, error) {
	var cfg LabConfig
	m, outcomes, err := ReadAgentEvidence(dir)
	if err != nil {
		return cfg, m, nil, nil, err
	}
	rawCfg, err := os.ReadFile(filepath.Join(dir, LabConfigFile))
	if err != nil {
		return cfg, m, nil, nil, fmt.Errorf("reading lab config: %v", err)
	}
	dec := json.NewDecoder(strings.NewReader(string(rawCfg)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return cfg, m, nil, nil, fmt.Errorf("malformed lab config: %v", err)
	}
	rawRep, err := os.ReadFile(filepath.Join(dir, LabReportsFile))
	if err != nil {
		return cfg, m, nil, nil, fmt.Errorf("reading lab reports: %v", err)
	}
	var results []LabResult
	rdec := json.NewDecoder(strings.NewReader(string(rawRep)))
	rdec.DisallowUnknownFields()
	if err := rdec.Decode(&results); err != nil {
		return cfg, m, nil, nil, fmt.Errorf("malformed lab reports: %v", err)
	}
	return cfg, m, outcomes, results, nil
}

// RenderLabReport builds the human report strictly from a verified
// evidence dir: config, per-execution blocks (instructions, metadata,
// events, tools, delegations, duration, tokens with provenance,
// retries, errors, changes, verdict) and the comparison verdict when
// the dir holds more than one result.
func RenderLabReport(cfg LabConfig, m AgentRunManifest, results []LabResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "agent-lab %s suite %s mode %s task %s\n", LabVersion, m.SuiteVersion, cfg.Mode, cfg.Task)
	fmt.Fprintf(&b, "evidence: %s sha256:%s git %s %s..%s\n",
		m.OutcomesFile, shortSHA(m.OutcomesSHA), m.GitHead, m.StartedAt, m.FinishedAt)
	for _, r := range results {
		fmt.Fprintf(&b, "\n== %s: %s ==\n", r.AgentID, r.Verdict)
		fmt.Fprintf(&b, "run %s agent %s session %s\n", r.RunID, r.AgentExecutionID, r.SessionID)
		fmt.Fprintf(&b, "duration %dms tokens %d in + %d out (%s) retries %d\n",
			r.DurationMS, r.TokensIn, r.TokensOut, r.TokenSource, r.Retries)
		if meta, err := json.Marshal(r.Metadata); err == nil {
			fmt.Fprintf(&b, "metadata: %s\n", meta)
		}
		fmt.Fprintf(&b, "instructions: %s\n", r.Instructions)
		fmt.Fprintf(&b, "events: %d [%s]\n", len(r.EventIDs), strings.Join(r.EventIDs, ", "))
		fmt.Fprintf(&b, "tools observed: [%s] (%s)\n", strings.Join(r.Tools, ", "), r.ToolsSource)
		if len(r.Delegations) == 0 {
			fmt.Fprintf(&b, "delegations: none (no routing in the Lab)\n")
		} else {
			for _, d := range r.Delegations {
				fmt.Fprintf(&b, "delegation %s: %s -> %s (%s)\n", d.DelegationID, d.FromAgent, d.ToAgent, d.Status)
			}
		}
		if len(r.Errors) == 0 {
			b.WriteString("errors: none\n")
		} else {
			fmt.Fprintf(&b, "errors: %s\n", strings.Join(r.Errors, " | "))
		}
		fmt.Fprintf(&b, "changed: [%s] deleted: [%s] workdir cleaned: %v\n",
			strings.Join(r.ChangedFiles, ", "), strings.Join(r.DeletedFiles, ", "), r.WorkdirCleaned)
		fmt.Fprintf(&b, "outcome: %s %s\n", r.Outcome.Status, shortLabDetail(r.Outcome.Detail))
		fmt.Fprintf(&b, "trace: %s\n", r.TraceHint)
	}
	if len(results) > 1 {
		winner, reason, evaluable := CompareLabVerdict(results)
		fmt.Fprintf(&b, "\ncomparison: winner %s (%s, %d evaluable)\n", winner, reason, evaluable)
	}
	return b.String()
}
