// Agent Lab rate-limit honesty hint (NOV-88 follow-up): when a run
// closes as timeout/infra without any host token, the report must say
// where to look instead of hiding a possible backend 429 behind a
// generic budget message. Shell fixtures only, no network/models.
package bench

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"regulus-ai/internal/trace"
)

// labNoTokensHintWant is the exact hint labFinishRun must append on
// timeout/infra verdicts with zero tokens.
const labNoTokensHintWant = "no tokens received from host (possible backend rate limit or outage; check host logs, e.g. opencode.log for RateLimit)"

func labErrorsJoined(res LabResult) string {
	return strings.Join(res.Errors, " | ")
}

// labTimeoutTokensStub sleeps until the budget deadline like
// labFixAgent does, but reports partial host usage alongside the
// timeout error so the with-tokens branch is exercisable.
type labTimeoutTokensStub struct {
	sleep time.Duration
	usage trace.HostUsage
}

func (s *labTimeoutTokensStub) Run(ctx context.Context, workdir, prompt, model string) (string, trace.HostUsage, error) {
	select {
	case <-ctx.Done():
		u := s.usage
		if u.Source == "" && (u.InputTokens > 0 || u.OutputTokens > 0) {
			u.Source = trace.SourceMeasuredHost
		}
		return "", u, ctx.Err()
	case <-time.After(s.sleep):
		return "", s.usage, nil
	}
}

func TestRunLabTimeoutZeroTokensAddsRateLimitHint(t *testing.T) {
	agent := mustLabAgent(t, "baseline")
	slow := &labFixAgent{sleep: 30 * time.Second}
	res := RunLab(context.Background(), slow, agent, labShellTask(), "exploration",
		LabConfig{Mode: LabModeSingle, Agent: "baseline", Task: "LAB1", BudgetS: 1}, t.TempDir())
	if res.Verdict != LabTimeout {
		t.Fatalf("verdict = %q, want timeout", res.Verdict)
	}
	if res.TokensIn+res.TokensOut != 0 {
		t.Fatalf("tokens = %d in + %d out, want zero", res.TokensIn, res.TokensOut)
	}
	if !strings.Contains(labErrorsJoined(res), labNoTokensHintWant) {
		t.Fatalf("timeout with zero tokens must carry the rate-limit hint, errors = %v", res.Errors)
	}
}

func TestRunLabTimeoutWithTokensOmitsHint(t *testing.T) {
	agent := mustLabAgent(t, "baseline")
	slow := &labTimeoutTokensStub{
		sleep: 30 * time.Second,
		usage: trace.HostUsage{InputTokens: 5, OutputTokens: 3},
	}
	res := RunLab(context.Background(), slow, agent, labShellTask(), "exploration",
		LabConfig{Mode: LabModeSingle, Agent: "baseline", Task: "LAB1", BudgetS: 1}, t.TempDir())
	if res.Verdict != LabTimeout {
		t.Fatalf("verdict = %q, want timeout", res.Verdict)
	}
	if res.TokensIn+res.TokensOut == 0 {
		t.Fatal("timeout-with-tokens setup must report tokens")
	}
	if strings.Contains(labErrorsJoined(res), labNoTokensHintWant) {
		t.Fatalf("timeout with tokens must not carry the hint, errors = %v", res.Errors)
	}
}

func TestRunLabInfraZeroTokensAddsRateLimitHint(t *testing.T) {
	agent := mustLabAgent(t, "baseline")
	broken := &labFixAgent{failErr: errors.New("boom"), failLeft: 1}
	res := RunLab(context.Background(), broken, agent, labShellTask(), "exploration",
		LabConfig{Mode: LabModeSingle, Agent: "baseline", Task: "LAB1", Retries: 0}, t.TempDir())
	if res.Verdict != LabInfraError {
		t.Fatalf("verdict = %q, want infra-error", res.Verdict)
	}
	if res.TokensIn+res.TokensOut != 0 {
		t.Fatalf("tokens = %d in + %d out, want zero", res.TokensIn, res.TokensOut)
	}
	if !strings.Contains(labErrorsJoined(res), labNoTokensHintWant) {
		t.Fatalf("infra with zero tokens must carry the rate-limit hint, errors = %v", res.Errors)
	}
}

func TestRunLabPassFailOmitHint(t *testing.T) {
	agent := mustLabAgent(t, "baseline")
	passRunner := &labFixAgent{writes: map[string]string{"out.txt": "fixed\n"}}
	passRes := RunLab(context.Background(), passRunner, agent, labShellTask(), "exploration",
		LabConfig{Mode: LabModeSingle, Agent: "baseline", Task: "LAB1"}, t.TempDir())
	if passRes.Verdict != LabPass {
		t.Fatalf("pass verdict = %q (%v), want pass", passRes.Verdict, passRes.Errors)
	}
	if strings.Contains(labErrorsJoined(passRes), labNoTokensHintWant) {
		t.Fatalf("pass must not carry the hint, errors = %v", passRes.Errors)
	}
	failRunner := &labFixAgent{}
	failRes := RunLab(context.Background(), failRunner, agent, labShellTask(), "exploration",
		LabConfig{Mode: LabModeSingle, Agent: "baseline", Task: "LAB1"}, t.TempDir())
	if failRes.Verdict != LabFail {
		t.Fatalf("fail verdict = %q, want fail", failRes.Verdict)
	}
	if strings.Contains(labErrorsJoined(failRes), labNoTokensHintWant) {
		t.Fatalf("fail must not carry the hint, errors = %v", failRes.Errors)
	}
}
