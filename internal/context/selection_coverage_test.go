// Coverage for the two finishSelection branches the budget tests never hit:
// a critical fragment left in the optional layer (critical-omitted warning +
// CriticalRecall) and essential tokens over budget (kept, with the
// conservative warning). Both are pure selector behaviour; no store or clock
// is involved.
package context

import (
	"strings"
	"testing"
)

func TestFinishSelectionCriticalOmittedAndEssentialOverBudget(t *testing.T) {
	sel := Selection{Report: Report{CorpusTokens: 100, CriticalTotal: 1}}
	layered := []Fragment{
		{Layer: LayerEssential, Title: "essential", Content: strings.Repeat("token ", 40)},
		{Layer: LayerOptional, Title: "critical omitted", Content: "critical", Critical: true, Tokens: 10},
	}
	out := finishSelection(sel, layered, Options{BudgetTokens: 1})

	if out.Report.CriticalRecall != 0 {
		t.Fatalf("CriticalRecall = %v, want 0 when the only critical fragment was omitted", out.Report.CriticalRecall)
	}
	for _, want := range []string{"critical fragments landed", "contexto crítico omitido", "budget de"} {
		found := false
		for _, warning := range out.Warnings {
			if strings.Contains(warning, want) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing warning %q in %v", want, out.Warnings)
		}
	}
}
