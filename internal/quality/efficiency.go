// Quality-adjusted efficiency and the promotion bridge for bench reports
// (F21.2 / NOV-155).
//
// This lives in quality rather than bench for a mechanical reason worth recording:
// bench cannot import context, because context imports orchestrate and orchestrate
// imports bench. quality already imports bench, so the join belongs here and the cycle
// stays closed.
package quality

import (
	"fmt"

	"regulus-ai/internal/bench"
	"regulus-ai/internal/context"
)

// Quality is a bench report's efficiency normalised per SUCCESSFUL task.
//
// Normalising per task instead of per success is how a fast failure dresses up as an
// improvement. The point of a quality-adjusted figure is that a run which fails more has
// to pay for it in the denominator.
type Quality struct {
	Tasks          int     `json:"tasks"`
	Passed         int     `json:"passed"`
	Failed         int     `json:"failed"`
	TokenProxy     int64   `json:"token_proxy"`
	TotalMS        int64   `json:"total_ms"`
	Reps           int     `json:"reps"`
	TokenPerPassed float64 `json:"token_proxy_per_passed"`
	MSPerPassed    float64 `json:"ms_per_passed"`
	// Known is false when nothing passed. The rates are then UNKNOWN, not zero: a zero
	// would read as "free", which is the opposite of what a total failure is.
	Known  bool   `json:"known"`
	Reason string `json:"reason,omitempty"`
}

// Adjust normalises a bench report per successful task.
func Adjust(rep bench.Report) Quality {
	q := Quality{
		Tasks: len(rep.Tasks), Passed: rep.Passed, Failed: rep.Failed,
		TokenProxy: rep.TotalProxyTokens, TotalMS: rep.TotalMS, Reps: rep.Reps,
	}
	if q.Passed <= 0 {
		q.Reason = fmt.Sprintf("no successful task in %d: a per-success rate is unknown, not zero", q.Tasks)
		return q
	}
	q.Known = true
	q.TokenPerPassed = float64(rep.TotalProxyTokens) / float64(q.Passed)
	q.MSPerPassed = float64(rep.TotalMS) / float64(q.Passed)
	return q
}

// TokenProvenanceOf reports what kind of token figure a report carries.
//
// The bench suite never sees host token counts: it prices prompt and detail at chars/4.
// Saying "proxy" is what keeps the promotion rule honest.
func TokenProvenanceOf(rep bench.Report) string {
	if rep.ProxyKnown {
		return context.ProvenanceProxy
	}
	return context.ProvenanceUnknown
}

// RecommendationFor turns a bench comparison into the input context.Evaluate decides.
func RecommendationFor(name string, cmp bench.Comparison, reversal string) context.Recommendation {
	return context.Recommendation{
		Name:                name,
		Baseline:            context.Metric{Value: cmp.BaseProxy, Provenance: TokenProvenanceOf(cmp.Base)},
		Candidate:           context.Metric{Value: cmp.CandProxy, Provenance: TokenProvenanceOf(cmp.Candidate)},
		EssentialsPreserved: cmp.Regressions == 0,
		QualityRegressed:    cmp.Regressions > 0,
		Reversal:            reversal,
	}
}

// PromotionVerdict is the consumer F19.4 shipped without.
//
// Bench tokens are always a proxy, so the honest verdict for a token saving measured
// this way is "inconclusive": a proxy is a reason to keep measuring, never a reason to
// promote. The conclusion is computed by the rule instead of asserted in prose.
//
// Note the boundary: every bench saving is inconclusive BY CONSTRUCTION, because the
// suite prices tokens at chars/4 and TokenProvenanceOf can only return proxy or unknown.
// Adopting from bench data would need a measured provenance path that does not exist
// yet; this call is where it would flow when it does.
func PromotionVerdict(name string, cmp bench.Comparison, reversal string) (string, string) {
	return context.Evaluate(RecommendationFor(name, cmp, reversal))
}
