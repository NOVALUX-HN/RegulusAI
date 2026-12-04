// Agent Lab container checks (TDD RED): the container path for lab
// checks runs through Docker with the same env shape as the bare
// pxexec path, except FIXTURE_DIR which always points at /work.
package bench

import (
	"context"
	"errors"
	"strings"
	"testing"

	"regulus-ai/internal/pxexec"
)

func TestValidateLabConfigContainerRequiresImage(t *testing.T) {
	corpus := []AgentTask{labShellTask()}
	if err := ValidateLabConfig(LabConfig{Mode: LabModeSingle, Agent: "baseline", Task: "LAB1"}, corpus); err != nil {
		t.Fatalf("bare config must stay valid: %v", err)
	}
	if err := ValidateLabConfig(LabConfig{Mode: LabModeSingle, Agent: "baseline", Task: "LAB1", Container: true}, corpus); err == nil {
		t.Fatal("container without image must fail validation")
	}
	ok := LabConfig{Mode: LabModeSingle, Agent: "baseline", Task: "LAB1", Container: true, ContainerImage: DefaultLabCheckImage}
	if err := ValidateLabConfig(ok, corpus); err != nil {
		t.Fatalf("container with image must validate: %v", err)
	}
	if DefaultLabCheckImage != "regulus-lab-check:local" {
		t.Fatalf("default image = %q, want regulus-lab-check:local", DefaultLabCheckImage)
	}
}

func TestLabConfigContainerRoundTrip(t *testing.T) {
	corpus := []AgentTask{labShellTask()}
	cfg := LabConfig{Mode: LabModeSingle, Agent: "anchored", Task: "LAB1", Seed: 11, Container: true, ContainerImage: "custom:img"}
	path := t.TempDir() + "/lab.json"
	if err := ExportLabConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	back, err := LoadLabConfig(path, corpus)
	if err != nil {
		t.Fatal(err)
	}
	if !back.Container || back.ContainerImage != "custom:img" {
		t.Fatalf("container fields must round-trip: %+v", back)
	}
}

func TestRunCheckContainerBuildsDockerArgs(t *testing.T) {
	old := containerExecFunc
	defer func() { containerExecFunc = old }()
	var gotName string
	var gotArgs []string
	containerExecFunc = func(ctx context.Context, name string, args ...string) (string, int, error) {
		gotName = name
		gotArgs = append([]string{}, args...)
		return "ok\n", 0, nil
	}
	env := []string{"PATH=/usr/bin", "FIXTURE_DIR=/work"}
	res, err := RunCheckContainer(context.Background(), "img:1", "/tmp/wd", []string{"bash", "-c", "go test ./..."}, env)
	if err != nil {
		t.Fatalf("container run failed: %v", err)
	}
	if res.Outcome != pxexec.OutcomePass {
		t.Fatalf("outcome = %q, want PASS", res.Outcome)
	}
	if gotName != "docker" {
		t.Fatalf("runner must shell out to docker, got %q", gotName)
	}
	flat := strings.Join(gotArgs, " ")
	for _, want := range []string{"run", "--rm", "--network", "none", "/tmp/wd:/work", "/work", "img:1", "bash"} {
		if !strings.Contains(flat, want) {
			t.Fatalf("docker args miss %q: %q", want, flat)
		}
	}
	if !strings.Contains(flat, "--env") || !strings.Contains(flat, "FIXTURE_DIR=/work") {
		t.Fatalf("docker args must carry the env with FIXTURE_DIR=/work: %q", flat)
	}
}

func TestRunCheckContainerMapsCheckFailure(t *testing.T) {
	old := containerExecFunc
	defer func() { containerExecFunc = old }()
	containerExecFunc = func(ctx context.Context, name string, args ...string) (string, int, error) {
		return "boom\n", 1, nil
	}
	res, err := RunCheckContainer(context.Background(), "img:1", "/w", []string{"go", "test", "./..."}, nil)
	if err != nil {
		t.Fatalf("check failure is not infra: %v", err)
	}
	if res.Outcome != pxexec.OutcomeFail {
		t.Fatalf("outcome = %q, want FAIL", res.Outcome)
	}
	if !strings.Contains(res.Combined, "boom") {
		t.Fatalf("failure output must be kept: %q", res.Combined)
	}
}

func TestRunCheckContainerUnreachable(t *testing.T) {
	old := containerExecFunc
	defer func() { containerExecFunc = old }()
	containerExecFunc = func(ctx context.Context, name string, args ...string) (string, int, error) {
		return "Cannot connect to the Docker daemon. Is the docker daemon running?", -1, errors.New("exit 1")
	}
	_, err := RunCheckContainer(context.Background(), "img:1", "/w", []string{"go", "test", "./..."}, nil)
	if !errors.Is(err, ErrContainerUnreachable) {
		t.Fatalf("daemon down must map to ErrContainerUnreachable, got %v", err)
	}
}

func TestLabEvaluateCheckContainerRewritesFixtureDir(t *testing.T) {
	old := labRunCheckContainer
	defer func() { labRunCheckContainer = old }()
	var gotEnv []string
	var gotWork string
	labRunCheckContainer = func(ctx context.Context, image, workdir string, check []string, env []string) (pxexec.Result, error) {
		gotWork = workdir
		gotEnv = append([]string{}, env...)
		return pxexec.Result{Outcome: pxexec.OutcomePass, Combined: "ok"}, nil
	}
	agent := mustLabAgent(t, "baseline")
	res := RunLab(context.Background(), &labFixAgent{}, agent, labShellTask(), "exploration",
		LabConfig{Mode: LabModeSingle, Agent: "baseline", Task: "LAB1", Container: true, ContainerImage: "img:1"}, t.TempDir())
	if res.Verdict != LabPass {
		t.Fatalf("container verdict = %q (%v), want pass", res.Verdict, res.Errors)
	}
	joined := "\n" + strings.Join(gotEnv, "\n") + "\n"
	if !strings.Contains(joined, "\nFIXTURE_DIR=/work\n") {
		t.Fatalf("container env must rewrite FIXTURE_DIR to /work, got %v", gotEnv)
	}
	if strings.Contains(joined, "FIXTURE_DIR="+gotWork) && gotWork != "/work" {
		t.Fatalf("container env must not leak the host workdir: %v", gotEnv)
	}
}

func TestLabEvaluateCheckContainerUnreachableIsInfra(t *testing.T) {
	old := labRunCheckContainer
	defer func() { labRunCheckContainer = old }()
	labRunCheckContainer = func(ctx context.Context, image, workdir string, check []string, env []string) (pxexec.Result, error) {
		return pxexec.Result{}, ErrContainerUnreachable
	}
	agent := mustLabAgent(t, "baseline")
	res := RunLab(context.Background(), &labFixAgent{}, agent, labShellTask(), "exploration",
		LabConfig{Mode: LabModeSingle, Agent: "baseline", Task: "LAB1", Container: true, ContainerImage: "img:1"}, t.TempDir())
	if res.Verdict != LabInfraError {
		t.Fatalf("unreachable verdict = %q, want infra-error", res.Verdict)
	}
	joined := strings.Join(res.Errors, " ")
	if !strings.Contains(joined, "Docker Desktop") || !strings.Contains(joined, "WSL") {
		t.Fatalf("infra error must tell the user to start Docker Desktop and enable WSL integration, got %q", joined)
	}
}

func TestLabEvaluateCheckBareStillUsesPxexec(t *testing.T) {
	old := labRunCheckContainer
	defer func() { labRunCheckContainer = old }()
	labRunCheckContainer = func(ctx context.Context, image, workdir string, check []string, env []string) (pxexec.Result, error) {
		t.Fatal("bare runs must not touch the container runner")
		return pxexec.Result{}, nil
	}
	agent := mustLabAgent(t, "anchored")
	runner := &labFixAgent{writes: map[string]string{"out.txt": "fixed\n"}}
	res := RunLab(context.Background(), runner, agent, labShellTask(), "exploration",
		LabConfig{Mode: LabModeSingle, Agent: "anchored", Task: "LAB1"}, t.TempDir())
	if res.Verdict != LabPass {
		t.Fatalf("bare verdict = %q (%v), want pass", res.Verdict, res.Errors)
	}
}
