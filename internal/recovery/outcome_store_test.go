// Persistence coverage for recovery outcomes: a save/load round trip,
// the absent-file rule (not an error), and the refusals that keep a
// fabricated or foreign document from being read as measured history.
package recovery

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOutcomeStoreRoundTripAndRefusals(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC()
	rec, err := NewRun("r1", now)
	if err != nil {
		t.Fatalf("new run: %v", err)
	}
	if _, err := SaveRun(dir, rec, now); err != nil {
		t.Fatalf("save run: %v", err)
	}
	before := cp(StateFailed, 1, 1, 0)
	after := cp(StateSucceeded, 1, 2, 0)
	outcome, err := NewStrategyOutcome(StrategyRetry, before, after, Circuit{}, Circuit{}, time.Second, now)
	if err != nil {
		t.Fatalf("new outcome: %v", err)
	}

	path, err := SaveOutcomes(dir, "r1", []StrategyOutcome{outcome}, now)
	if err != nil {
		t.Fatalf("save outcomes: %v", err)
	}
	if path == "" {
		t.Fatal("save must name the file it wrote")
	}
	loaded, err := LoadOutcomes(dir, "r1")
	if err != nil {
		t.Fatalf("load outcomes: %v", err)
	}
	if len(loaded) != 1 || loaded[0].Strategy != StrategyRetry {
		t.Fatalf("loaded = %+v, want one retry record", loaded)
	}

	// A run that never recorded an outcome has no history, not an error.
	missing, err := LoadOutcomes(dir, "never-recorded")
	if err != nil || len(missing) != 0 {
		t.Fatalf("missing file must be empty and nil, got %+v %v", missing, err)
	}

	badJSON, err := OutcomesPath(dir, "badjson")
	if err != nil {
		t.Fatalf("outcomes path: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(badJSON), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badJSON, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOutcomes(dir, "badjson"); err == nil || !strings.Contains(err.Error(), "unreadable") {
		t.Fatalf("corrupt JSON must be refused as unreadable, got %v", err)
	}

	if err := os.WriteFile(badJSON, []byte(`{"version":"foreign","run_id":"badjson","outcomes":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOutcomes(dir, "badjson"); err == nil || !strings.Contains(err.Error(), "version") {
		t.Fatalf("a foreign version must be refused, got %v", err)
	}

	badOutcome, err := OutcomesPath(dir, "badoutcome")
	if err != nil {
		t.Fatalf("outcomes path: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(badOutcome), 0o755); err != nil {
		t.Fatal(err)
	}
	doc := `{"version":"` + OutcomeVersion + `","run_id":"badoutcome","outcomes":[{"version":"` + OutcomeVersion + `","task_id":"t1","strategy":"vibes"}]}`
	if err := os.WriteFile(badOutcome, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOutcomes(dir, "badoutcome"); err == nil || !strings.Contains(err.Error(), "validation") {
		t.Fatalf("an invalid outcome must fail validation, got %v", err)
	}

	invalid := outcome
	invalid.Strategy = "vibes"
	if _, err := SaveOutcomes(dir, "r1", []StrategyOutcome{invalid}, now); err == nil {
		t.Fatal("SaveOutcomes must refuse a record that cannot be a measurement")
	}
}
