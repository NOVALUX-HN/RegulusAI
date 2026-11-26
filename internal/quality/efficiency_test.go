package quality

import (
	"strings"
	"testing"

	"regulus-ai/internal/bench"
	"regulus-ai/internal/context"
)

// controlled is a report that has been repeated, so bench.Compare will decide on it.
func controlled(rep bench.Report) bench.Report {
	rep.Reps = bench.MinReps
	return rep
}

func TestAdjustNormalisesPerPassedTask(t *testing.T) {
	rep := controlled(bench.RunN("tree", "abc", bench.MinReps, 0))
	q := Adjust(rep)
	if !q.Known {
		t.Fatalf("known = false on a green run: %s", q.Reason)
	}
	if q.Tasks != len(rep.Tasks) || q.Passed != rep.Passed {
		t.Fatalf("counts = %d/%d, want %d/%d", q.Passed, q.Tasks, rep.Passed, len(rep.Tasks))
	}
	want := float64(rep.TotalProxyTokens) / float64(rep.Passed)
	if q.TokenPerPassed != want {
		t.Fatalf("token per passed = %f, want %f", q.TokenPerPassed, want)
	}
	if q.Reps != rep.Reps {
		t.Fatalf("reps = %d, want %d", q.Reps, rep.Reps)
	}
}

// A total failure has no per-success rate, and zero would read as "free".
func TestAdjustUnknownWhenNothingPassed(t *testing.T) {
	rep := bench.Report{
		Tasks:            []bench.TaskResult{{ID: "T1", Pass: false}, {ID: "T2", Pass: false}},
		Passed:           0,
		Failed:           2,
		TotalProxyTokens: 100,
	}
	q := Adjust(rep)
	if q.Known {
		t.Fatal("known = true with zero passed tasks")
	}
	if q.TokenPerPassed != 0 || q.MSPerPassed != 0 {
		t.Fatalf("rates = %f/%f, want 0 with Known=false", q.TokenPerPassed, q.MSPerPassed)
	}
	if !strings.Contains(q.Reason, "unknown, not zero") {
		t.Fatalf("reason must say the rate is unknown, got %q", q.Reason)
	}
}

// The promotion rule refuses a saving it cannot measure, which is every bench saving:
// the suite prices tokens at chars/4, so the provenance is always proxy.
func TestPromotionVerdictRefusesAProxySaving(t *testing.T) {
	base := controlled(bench.RunN("tree", "abc", bench.MinReps, 0))
	cand := base
	cand.TotalProxyTokens = base.TotalProxyTokens - 100
	cmp := bench.Compare(base, cand)
	if cmp.DeltaProxy >= 0 {
		t.Fatalf("fixture must be cheaper: delta = %d", cmp.DeltaProxy)
	}
	verdict, reason := PromotionVerdict("cheaper candidate", cmp, "TE_TOOLSET=full")
	if verdict != context.VerdictInconclusive {
		t.Fatalf("verdict = %s, want inconclusive (bench tokens are a proxy): %s", verdict, reason)
	}
	if !strings.Contains(reason, "not measured") {
		t.Fatalf("reason must name the missing measurement, got %q", reason)
	}
}

// Quality first: a regression rejects before the token arithmetic runs at all.
func TestPromotionVerdictRejectsRegressionFirst(t *testing.T) {
	base := controlled(bench.RunN("tree", "abc", bench.MinReps, 0))
	// Deep-copy the task slice: `cand := base` shares the backing array, so mutating
	// cand.Tasks[0] would also mutate the baseline and the fixture would show no
	// regression at all. Same trap as a struct copy sharing a map.
	cand := base
	cand.Tasks = append([]bench.TaskResult(nil), base.Tasks...)
	cand.Tasks[0].Pass = false
	cand.Passed--
	cand.Failed++
	cand.TotalProxyTokens = base.TotalProxyTokens - 100
	cmp := bench.Compare(base, cand)
	if cmp.Regressions == 0 {
		t.Fatal("fixture must regress")
	}
	verdict, reason := PromotionVerdict("regressed candidate", cmp, "TE_TOOLSET=full")
	if verdict != context.VerdictReject {
		t.Fatalf("verdict = %s, want reject", verdict)
	}
	if !strings.Contains(reason, "quality regression") {
		t.Fatalf("reason must name the regression, got %q", reason)
	}
}

// No saving is not a promotion, however clean the run is.
func TestPromotionVerdictRejectsNoSaving(t *testing.T) {
	base := controlled(bench.RunN("tree", "abc", bench.MinReps, 0))
	cand := controlled(bench.RunN("candidate", "abc", bench.MinReps, 0))
	cmp := bench.Compare(base, cand)
	if cmp.DeltaProxy != 0 {
		t.Fatalf("fixture must have no delta, got %d", cmp.DeltaProxy)
	}
	verdict, reason := PromotionVerdict("identical", cmp, "TE_TOOLSET=full")
	if verdict != context.VerdictReject {
		t.Fatalf("verdict = %s, want reject", verdict)
	}
	if !strings.Contains(reason, "no saving") {
		t.Fatalf("reason must say there is no saving, got %q", reason)
	}
}
