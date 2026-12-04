// Agent Lab container checks (TDD RED): the container path for lab
// checks runs through Docker with the same env shape as the bare
// pxexec path, except FIXTURE_DIR which always points at /work.
package bench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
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
	t.Setenv("REGULUS_DOCKER_BIN", "docker")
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
	t.Setenv("REGULUS_DOCKER_BIN", "docker")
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
	t.Setenv("REGULUS_DOCKER_BIN", "docker")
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
	oldWSL := isWSLLab
	isWSLLab = func() bool { return false }
	defer func() { isWSLLab = oldWSL }()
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
	oldWSL := isWSLLab
	isWSLLab = func() bool { return false }
	defer func() { isWSLLab = oldWSL }()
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

// WSL detection: distro marker wins, otherwise the kernel release
// string decides (case-insensitive); a missing file means bare.
func TestIsWSLLabDetection(t *testing.T) {
	oldGetenv := labGetenv
	oldProc := labReadProcVersion
	defer func() { labGetenv = oldGetenv; labReadProcVersion = oldProc }()
	for _, tc := range []struct {
		name string
		env  string
		proc string
		perr error
		want bool
	}{
		{"distro marker wins", "Ubuntu", "Linux generic", nil, true},
		{"microsoft kernel", "", "Linux version 5.15.133.1-microsoft-standard-WSL2", nil, true},
		{"microsoft case-insensitive", "", "Linux MICROSOFT wsl", nil, true},
		{"plain linux", "", "Linux version 6.8.0-generic", nil, false},
		{"proc missing", "", "", errors.New("no proc"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			labGetenv = func(k string) string {
				if k == "WSL_DISTRO_NAME" {
					return tc.env
				}
				return os.Getenv(k)
			}
			labReadProcVersion = func() (string, error) { return tc.proc, tc.perr }
			if got := isWSLLab(); got != tc.want {
				t.Fatalf("isWSLLab() = %v, want %v (env %q proc %q)", got, tc.want, tc.env, tc.proc)
			}
		})
	}
}

// Docker binary resolution order: explicit override, PATH, then WSL
// interop; nothing found is an actionable infra error.
func TestResolveLabDockerBinOverride(t *testing.T) {
	oldGetenv, oldLook, oldWSL := labGetenv, labDockerLookPath, isWSLLab
	defer func() { labGetenv = oldGetenv; labDockerLookPath = oldLook; isWSLLab = oldWSL }()
	labGetenv = func(k string) string {
		if k == "REGULUS_DOCKER_BIN" {
			return "/custom/docker"
		}
		return ""
	}
	labDockerLookPath = func(string) (string, error) { return "", errors.New("nope") }
	isWSLLab = func() bool { return false }
	got, err := resolveLabDockerBin()
	if err != nil || got != "/custom/docker" {
		t.Fatalf("override = %q, %v; want /custom/docker", got, err)
	}
}

func TestResolveLabDockerBinPath(t *testing.T) {
	oldGetenv, oldLook, oldWSL := labGetenv, labDockerLookPath, isWSLLab
	defer func() { labGetenv = oldGetenv; labDockerLookPath = oldLook; isWSLLab = oldWSL }()
	labGetenv = func(string) string { return "" }
	labDockerLookPath = func(string) (string, error) { return "/usr/bin/docker", nil }
	isWSLLab = func() bool { return false }
	got, err := resolveLabDockerBin()
	if err != nil || got != "/usr/bin/docker" {
		t.Fatalf("path = %q, %v; want /usr/bin/docker", got, err)
	}
}

func TestResolveLabDockerBinInterop(t *testing.T) {
	oldGetenv, oldLook, oldWSL, oldCmd, oldWsl := labGetenv, labDockerLookPath, isWSLLab, labCmdExe, labWslPath
	defer func() {
		labGetenv, labDockerLookPath, isWSLLab, labCmdExe, labWslPath = oldGetenv, oldLook, oldWSL, oldCmd, oldWsl
	}()
	labGetenv = func(string) string { return "" }
	labDockerLookPath = func(string) (string, error) { return "", errors.New("not on PATH") }
	isWSLLab = func() bool { return true }
	labCmdExe = func(argv ...string) (string, error) {
		return "C:\\Program Files\\Docker\\Docker\\resources\\bin\\docker.exe\r\nC:\\other\\docker.exe\r\n", nil
	}
	labWslPath = func(win string) (string, error) {
		if win != `C:\Program Files\Docker\Docker\resources\bin\docker.exe` {
			t.Fatalf("interop must convert the first where line, got %q", win)
		}
		return "/mnt/c/Program Files/Docker/Docker/resources/bin/docker.exe", nil
	}
	got, err := resolveLabDockerBin()
	if err != nil || got != "/mnt/c/Program Files/Docker/Docker/resources/bin/docker.exe" {
		t.Fatalf("interop = %q, %v", got, err)
	}
}

func TestResolveLabDockerBinFailure(t *testing.T) {
	oldGetenv, oldLook, oldWSL, oldCmd := labGetenv, labDockerLookPath, isWSLLab, labCmdExe
	defer func() { labGetenv, labDockerLookPath, isWSLLab, labCmdExe = oldGetenv, oldLook, oldWSL, oldCmd }()
	labGetenv = func(string) string { return "" }
	labDockerLookPath = func(string) (string, error) { return "", errors.New("not found") }
	isWSLLab = func() bool { return true }
	labCmdExe = func(argv ...string) (string, error) { return "", errors.New("no cmd") }
	_, err := resolveLabDockerBin()
	if !errors.Is(err, ErrContainerUnreachable) {
		t.Fatalf("missing binary must map to ErrContainerUnreachable, got %v", err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "Docker Desktop") || !strings.Contains(msg, "integration") {
		t.Fatalf("failure must be actionable (Docker Desktop + integration), got %q", msg)
	}
}

// Mount translation: /mnt/<letter>/rest becomes <LETTER>:/rest under
// WSL; everything else passes through.
func TestContainerMountSource(t *testing.T) {
	oldWSL := isWSLLab
	defer func() { isWSLLab = oldWSL }()
	isWSLLab = func() bool { return true }
	for _, tc := range []struct{ in, want string }{
		{"/mnt/c/Users/x", "C:/Users/x"},
		{"/mnt/d/data/sub", "D:/data/sub"},
		{"/tmp/wd", "/tmp/wd"},
		{`C:/Users/x`, `C:/Users/x`},
	} {
		if got := containerMountSource(tc.in); got != tc.want {
			t.Fatalf("mount(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	isWSLLab = func() bool { return false }
	if got := containerMountSource("/mnt/c/Users/x"); got != "/mnt/c/Users/x" {
		t.Fatalf("bare mount must stay intact, got %q", got)
	}
}

// Docker args carry the translated mount and the caller uid:gid.
func TestBuildContainerArgsUserAndMount(t *testing.T) {
	oldWSL, oldu, oldg := isWSLLab, labGetuid, labGetgid
	defer func() { isWSLLab, labGetuid, labGetgid = oldWSL, oldu, oldg }()
	isWSLLab = func() bool { return true }
	labGetuid = func() int { return 1234 }
	labGetgid = func() int { return 5678 }
	args := buildContainerArgs("img:1", "/mnt/c/Users/x/wd", []string{"go", "test", "./..."}, []string{"FIXTURE_DIR=/work"})
	flat := strings.Join(args, " ")
	if !strings.Contains(flat, "--user") || !strings.Contains(flat, "1234:5678") {
		t.Fatalf("args must carry --user 1234:5678: %q", flat)
	}
	if !strings.Contains(flat, "C:/Users/x/wd:/work") {
		t.Fatalf("args must mount the translated Windows path: %q", flat)
	}
	if strings.Contains(flat, "/mnt/c") {
		t.Fatalf("args must not leak the /mnt path to docker: %q", flat)
	}
}

// Container env remaps caches under /tmp and pins the toolchain.
func TestLabContainerEnvRemap(t *testing.T) {
	t.Setenv("GOCACHE", "/host/gocache")
	t.Setenv("HOME", "/host/home")
	env := labContainerEnv("r1", "s1")
	joined := "\n" + strings.Join(env, "\n") + "\n"
	for _, want := range []string{
		"\nFIXTURE_DIR=/work\n",
		"\nGOCACHE=/tmp/gocache\n",
		"\nGOMODCACHE=/tmp/gomodcache\n",
		"\nGOPATH=/tmp/gopath\n",
		"\nGOTMPDIR=/tmp/build\n",
		"\nHOME=/tmp\n",
		"\nGOTOOLCHAIN=local\n",
		"\nGOPROXY=off\n",
		"\nLAB_RUN_ID=r1\n",
		"\nLAB_SESSION=s1\n",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("container env misses %q in %v", strings.TrimSpace(want), env)
		}
	}
	for _, k := range []string{"GOCACHE=", "HOME=", "FIXTURE_DIR="} {
		if n := strings.Count(joined, "\n"+k); n != 1 {
			t.Fatalf("container env must carry %q exactly once, got %d in %v", k, n, env)
		}
	}
	if strings.Contains(joined, "/host/gocache") || strings.Contains(joined, "/host/home") {
		t.Fatalf("container env must not leak host cache paths: %v", env)
	}
}

// Container workdir lives under the Windows Temp parent under WSL;
// bare runs keep the previous location.
func TestLabMakeWorkdirContainerUsesWindowsTemp(t *testing.T) {
	oldWSL, oldParent := isWSLLab, labWindowsWorkParent
	defer func() { isWSLLab, labWindowsWorkParent = oldWSL, oldParent }()
	parent := t.TempDir()
	isWSLLab = func() bool { return true }
	labWindowsWorkParent = func() (string, error) { return parent, nil }
	l := &labExecution{cfg: LabConfig{Mode: LabModeSingle, Container: true}, res: &LabResult{}}
	if !l.labMakeWorkdir() {
		t.Fatalf("workdir failed: %v", l.res.Errors)
	}
	defer func() { _ = os.RemoveAll(l.work) }()
	rel, err := filepath.Rel(parent, l.work)
	if err != nil || strings.HasPrefix(rel, "..") {
		t.Fatalf("container workdir %q must live under Windows Temp %q", l.work, parent)
	}
}

// Container host validation: --container-host needs an image exactly
// like --container (the host runs inside the same check image).
func TestValidateLabConfigContainerHostRequiresImage(t *testing.T) {
	corpus := []AgentTask{labShellTask()}
	if err := ValidateLabConfig(LabConfig{Mode: LabModeSingle, Agent: "baseline", Task: "LAB1", ContainerHost: true}, corpus); err == nil {
		t.Fatal("container-host without image must fail validation")
	}
	ok := LabConfig{Mode: LabModeSingle, Agent: "baseline", Task: "LAB1", ContainerHost: true, ContainerImage: DefaultLabCheckImage}
	if err := ValidateLabConfig(ok, corpus); err != nil {
		t.Fatalf("container-host with image must validate: %v", err)
	}
	both := LabConfig{Mode: LabModeSingle, Agent: "baseline", Task: "LAB1", Container: true, ContainerHost: true, ContainerImage: DefaultLabCheckImage}
	if err := ValidateLabConfig(both, corpus); err != nil {
		t.Fatalf("container checks plus container host must validate together: %v", err)
	}
}

// Container host args: only the workdir mounted at /work, the auth
// file read-only, same uid/gid and jailed env as checks, but NO
// --network none: the host must reach the model API (egress
// allowlist is future work, documented on buildHostContainerArgs).
func TestRunHostContainerBuildsDockerArgs(t *testing.T) {
	t.Setenv("REGULUS_DOCKER_BIN", "docker")
	t.Setenv("REGULUS_LAB_AUTH_MOUNT", "/tmp/auth.json")
	oldWSL, oldu, oldg := isWSLLab, labGetuid, labGetgid
	defer func() { isWSLLab, labGetuid, labGetgid = oldWSL, oldu, oldg }()
	isWSLLab = func() bool { return false }
	labGetuid = func() int { return 1234 }
	labGetgid = func() int { return 5678 }
	old := containerExecFunc
	defer func() { containerExecFunc = old }()
	var gotArgs []string
	containerExecFunc = func(ctx context.Context, name string, args ...string) (string, int, error) {
		gotArgs = append([]string{}, args...)
		return "", 0, nil
	}
	r := ContainerHostRunner{Image: "img:1", RunID: "r1", Session: "s1"}
	if _, _, err := r.Run(context.Background(), "/tmp/wd", "do the thing", "m1"); err != nil {
		t.Fatalf("container host run failed: %v", err)
	}
	flat := strings.Join(gotArgs, " ")
	for _, want := range []string{
		"run", "--rm", "/tmp/wd:/work", "-w", "/work",
		"--user", "1234:5678",
		"/tmp/auth.json:/home/agent/.local/share/opencode/auth.json:ro",
		"img:1", "opencode", "run", "--format", "json", "--model", "m1", "do the thing",
		"FIXTURE_DIR=/work", "HOME=/tmp",
	} {
		if !strings.Contains(flat, want) {
			t.Fatalf("host docker args miss %q: %q", want, flat)
		}
	}
	if strings.Contains(flat, "--network") {
		t.Fatalf("host docker args must not jail the network (the host calls the model API): %q", flat)
	}
}

// Container host without REGULUS_LAB_AUTH_MOUNT refuses with an
// actionable error instead of silently running bare.
func TestRunHostContainerNeedsAuthMount(t *testing.T) {
	t.Setenv("REGULUS_DOCKER_BIN", "docker")
	oldGetenv := labGetenv
	defer func() { labGetenv = oldGetenv }()
	labGetenv = func(k string) string {
		if k == "REGULUS_LAB_AUTH_MOUNT" {
			return ""
		}
		return os.Getenv(k)
	}
	old := containerExecFunc
	defer func() { containerExecFunc = old }()
	containerExecFunc = func(ctx context.Context, name string, args ...string) (string, int, error) {
		t.Fatal("missing auth mount must fail before docker ever runs")
		return "", 0, nil
	}
	r := ContainerHostRunner{Image: "img:1", RunID: "r1", Session: "s1"}
	_, _, err := r.Run(context.Background(), "/tmp/wd", "prompt", "")
	if err == nil {
		t.Fatal("missing auth mount must fail, never fall back to bare")
	}
	if !strings.Contains(err.Error(), "REGULUS_LAB_AUTH_MOUNT") {
		t.Fatalf("auth error must name the variable, got %q", err.Error())
	}
}

// A daemon problem under the host container maps to
// ErrContainerUnreachable, never to a host failure.
func TestRunHostContainerUnreachable(t *testing.T) {
	t.Setenv("REGULUS_DOCKER_BIN", "docker")
	t.Setenv("REGULUS_LAB_AUTH_MOUNT", "/tmp/auth.json")
	oldWSL := isWSLLab
	isWSLLab = func() bool { return false }
	defer func() { isWSLLab = oldWSL }()
	old := containerExecFunc
	defer func() { containerExecFunc = old }()
	containerExecFunc = func(ctx context.Context, name string, args ...string) (string, int, error) {
		return "Cannot connect to the Docker daemon. Is the docker daemon running?", -1, errors.New("exit 1")
	}
	r := ContainerHostRunner{Image: "img:1", RunID: "r1", Session: "s1"}
	_, _, err := r.Run(context.Background(), "/tmp/wd", "prompt", "")
	if !errors.Is(err, ErrContainerUnreachable) {
		t.Fatalf("daemon down must map to ErrContainerUnreachable, got %v", err)
	}
}

// Selection: --container-host runs the host through Docker (the bare
// runner never runs); a trivially passing check then passes.
func TestLabRunHostSelectsContainerRunner(t *testing.T) {
	t.Setenv("REGULUS_DOCKER_BIN", "docker")
	t.Setenv("REGULUS_LAB_AUTH_MOUNT", "/tmp/auth.json")
	oldWSL := isWSLLab
	isWSLLab = func() bool { return false }
	defer func() { isWSLLab = oldWSL }()
	old := containerExecFunc
	defer func() { containerExecFunc = old }()
	called := false
	containerExecFunc = func(ctx context.Context, name string, args ...string) (string, int, error) {
		called = true
		return "", 0, nil
	}
	calls := 0
	bare := &labFixAgent{calls: &calls}
	task := AgentTask{ID: "LAB1", Title: "noop", Lang: "shell", Prompt: "noop",
		Files: map[string]string{}, Check: []string{"true"}, BudgetS: 60}
	agent := mustLabAgent(t, "baseline")
	res := RunLab(context.Background(), bare, agent, task, "exploration",
		LabConfig{Mode: LabModeSingle, Agent: "baseline", Task: "LAB1", ContainerHost: true, ContainerImage: "img:1"}, t.TempDir())
	if !called {
		t.Fatal("container-host must run the host through Docker")
	}
	if calls != 0 {
		t.Fatalf("container-host must not run the bare runner (calls = %d)", calls)
	}
	if res.Verdict != LabPass {
		t.Fatalf("container-host verdict = %q (%v), want pass", res.Verdict, res.Errors)
	}
}

// Infra: a dead daemon under the host container is infra-error with
// the same actionable hint as container checks.
func TestLabRunHostContainerUnreachableIsInfra(t *testing.T) {
	t.Setenv("REGULUS_DOCKER_BIN", "docker")
	t.Setenv("REGULUS_LAB_AUTH_MOUNT", "/tmp/auth.json")
	oldWSL := isWSLLab
	isWSLLab = func() bool { return false }
	defer func() { isWSLLab = oldWSL }()
	old := containerExecFunc
	defer func() { containerExecFunc = old }()
	containerExecFunc = func(ctx context.Context, name string, args ...string) (string, int, error) {
		return "Cannot connect to the Docker daemon. Is the docker daemon running?", -1, errors.New("exit 1")
	}
	agent := mustLabAgent(t, "baseline")
	res := RunLab(context.Background(), &labFixAgent{}, agent, labShellTask(), "exploration",
		LabConfig{Mode: LabModeSingle, Agent: "baseline", Task: "LAB1", ContainerHost: true, ContainerImage: "img:1"}, t.TempDir())
	if res.Verdict != LabInfraError {
		t.Fatalf("unreachable host verdict = %q, want infra-error", res.Verdict)
	}
	joined := strings.Join(res.Errors, " ")
	if !strings.Contains(joined, "Docker Desktop") || !strings.Contains(joined, "WSL") {
		t.Fatalf("host infra error must tell the user to start Docker Desktop and enable WSL integration, got %q", joined)
	}
}

// Bare intact: without the flag the host still runs bare and Docker
// is never touched.
func TestLabRunHostBareIgnoresDocker(t *testing.T) {
	old := containerExecFunc
	defer func() { containerExecFunc = old }()
	containerExecFunc = func(ctx context.Context, name string, args ...string) (string, int, error) {
		t.Fatal("bare runs must not touch Docker")
		return "", 0, nil
	}
	agent := mustLabAgent(t, "anchored")
	runner := &labFixAgent{writes: map[string]string{"out.txt": "fixed\n"}}
	res := RunLab(context.Background(), runner, agent, labShellTask(), "exploration",
		LabConfig{Mode: LabModeSingle, Agent: "anchored", Task: "LAB1"}, t.TempDir())
	if res.Verdict != LabPass {
		t.Fatalf("bare verdict = %q (%v), want pass", res.Verdict, res.Errors)
	}
}

func TestLabMakeWorkdirBareIgnoresWindowsTemp(t *testing.T) {
	oldWSL, oldParent := isWSLLab, labWindowsWorkParent
	defer func() { isWSLLab, labWindowsWorkParent = oldWSL, oldParent }()
	isWSLLab = func() bool { return true }
	labWindowsWorkParent = func() (string, error) {
		t.Fatal("bare runs must not resolve the Windows Temp")
		return "", nil
	}
	l := &labExecution{cfg: LabConfig{Mode: LabModeSingle}, res: &LabResult{}}
	if !l.labMakeWorkdir() {
		t.Fatalf("bare workdir failed: %v", l.res.Errors)
	}
	defer func() { _ = os.RemoveAll(l.work) }()
	if l.work == "" {
		t.Fatal("bare workdir must be created")
	}
}
