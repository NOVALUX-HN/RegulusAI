# Agent Lab environment (F21.3 / NOV-156)

What it takes to run reproducible lab experiments on this machine, what is already in
place, and the one step a script cannot do for itself.

Read with `docs/quality-adjusted-performance-audit.md` (the baseline protocol) and
`docs/agent-lab.md` (what the lab does). This page is only about making it runnable here.

## Why everything runs in WSL

Smart App Control on the Windows host blocks execution of every freshly built PE, so
`regulus`, its test binaries and any headless agent must run inside WSL2. That is not a
preference; `docs/execution-backend.md` records the measurement behind it.

## What is verified on this machine

| Piece | State |
|---|---|
| WSL2 distro `Ubuntu` | present |
| Go toolchain in the distro | present (`~/local/go`) |
| `opencode` (the only host verified as `measured-host`) | **present, v2.2.5**, at `~/.local/bin/opencode` |
| Agent corpus | present: 44 tasks, 34 exploration + 10 holdout (22.7%) |
| Splits file | present: `bench/agent-splits-v3.json`, overlap refused by the loader |
| Provider credential | **present**: OpenCode Go + Console `stored` (`opencode auth list`); the preflight reads that, not the old `auth.json` path |
| Native Linux `opencode` | **present, v2.2.5**, at `~/.opencode/bin/opencode` — the lab resolves this first (see `scripts/regulus-wsl.sh` PATH): the `~/.local/bin` entry is a symlink to the Windows `.exe`, whose agent cannot see WSL `/tmp` fixtures |

## The runner

```bash
scripts/lab-wsl.sh --check
```

Preflight only: reports the host, its version, whether a provider credential exists, and
whether the splits file is present. Exit 0 when a real run could start, 3 when something
is missing, with the exact fix printed.

```bash
scripts/lab-wsl.sh bench agent-tasks --dry-run --split holdout
```

Validates corpus and splits and lists the selection **without any model call**. This
works today, with no credential, and is the path to use while the backend is being set up.

```bash
scripts/lab-wsl.sh bench agent-tasks --task AT1 --reps 3 --budget-s 120 \
    --evidence-dir .regulus/lab/at1
```

A real run. It spends model calls, so the preflight refuses to start it without a backend.

## Backend status: present since 2026-12-02 (transferred, not invented)

No provider credential existed in WSL, so the preflight refused every real run.
The Windows `opencode` already held OpenCode Go + Console auth; it was transferred
to the native WSL binary via `auth export` → 600-perm file outside the repo →
`auth import` → file shredded, and `auth list` confirms both `stored`. If the
credential ever lapses, either re-transfer or log in natively — two options,
neither needing Administrator:

**1. Interactive login, once.** Keeps a credential on this user account:

```bash
wsl -d Ubuntu -e bash -lc 'opencode auth login'
```

**2. A local OpenAI-compatible server, no cloud key.** Start it on the Windows host
(LM Studio, `llama.cpp --server`, `ollama`) and add a provider to
`~/.config/opencode/opencode.json` whose `baseURL` is the **Windows** host address.
Inside WSL, `127.0.0.1` is WSL itself:

```bash
ip route show default | awk '{print $3}'   # the Windows host, from inside WSL
```

Then re-run `scripts/lab-wsl.sh --check` and expect exit 0.

## The one change made outside this repository

`opencode` lives in `~/.local/bin`, and the distro's login shell did not have it on
`PATH`, so `scripts/regulus-wsl.sh` could not see it. `~/.profile` in the distro now
carries one marked block:

```
# regulus-lab-path: opencode lives here; added by scripts/lab-wsl.sh (remove this line to revert)
```

Remove that block to revert; nothing else outside the repository was touched.

## A defect found while wiring this, to fix before any experiment

`regulus bench agent-tasks --split holdout` **does not filter by split.** The value is
parsed (`internal/cli/bench_agent.go:82`), recorded in the outcomes and in the evidence
manifest (`:227`, `:274`), and never used to select tasks: the dry-run prints
`44 task(s)` for `--split holdout`.

That matters more than a wrong count. Every outcome would be labelled `split=holdout`
while exploration tasks had also run, which is exactly the overfitting the phase forbids —
and the evidence would look correct while being mislabelled.

It is the first step of F21.3, before any experiment runs. The fix belongs next to
`applyBenchAgentTaskFilter` (`internal/cli/bench_agent.go:167`) and needs a test that
`--split holdout` selects exactly the 10 holdout tasks.

## Smoke-run protocol once a backend exists

1. `scripts/lab-wsl.sh --check` → exit 0.
2. `--dry-run` on the intended split → the selection is what was asked for.
3. One task, `--reps 1`, tiny budget → confirm the outcome reports
   `TokenSource=measured-host` and not `proxy`. If it says `proxy` or `unknown`, the host
   did not report tokens and the run is not evidence.
4. Only then `--reps 3` over the split, with `--evidence-dir` and the F21.1 baseline
   protocol (`docs/quality-adjusted-performance-audit.md` §4).

## Resume protocol (F21.3 lesson, 2026-12-03)

`--check` only proves auth is stored; it never proves the model answers.
Rate limits surface as plain timeouts with `tokens 0+0 unknown` while the
provider error (`AI.Error.RateLimit`) only appears in `opencode.log`.
So before any matrix or resume:

1. Semaphore: one cheap known-fast task first (e.g. `bench lab compare
   --agents anchored,verify-first --task AT1 --budget-s 60 --evidence-dir
   <fresh-dir>`). AT1 passes in ~15s with a healthy backend.
2. Only if the semaphore reports measured tokens, run the matrix.
3. Resume natively with `--resume`: a task whose evidence dir already holds
   matching evaluable evidence (same task/agents/model/seed/flags) is
   skipped with `skipped (resume)` and its stored report reprinted — no
   host runs, no new model calls. Inconclusive (timeout/infra) or
   mismatched dirs always rerun. Never mix models silently: a resume with
   a different `--model` is a new experiment, not the same matrix.

## Native matrix without bash loops (2026-12-04)

Run a resumable per-task matrix natively; no bash `for` loop needed:

```bash
regulus bench lab matrix --tasks AT1,AT2 --agents baseline,anchored \
    --evidence-parent .regulus/lab/matrix-01 --resume
```

Each task reuses the `compare` path with
`--evidence-dir <parent>/<TASK>` (here `.regulus/lab/matrix-01/AT1`,
`.../AT2`). `--resume` propagates verbatim: tasks whose evidence dir
already holds matching evaluable evidence print `skipped (resume)` and
are not re-executed. Without `--evidence-parent` and `--resume`
everything runs again. Stdout carries one summary line per task
(`matrix <TASK>: exit <N>`); the exit is 0 when every task exits 0
and 1 when any task exits non-zero. Empty `--tasks` or an unknown
flag exits 2, as does an unknown task id.

## Containerized checks (Docker)

The evaluated fixture check can run jailed in Docker instead of on
the bare host. The agent host itself still runs on bare metal (see
the honest limit below); only the check moves into the container.

Prerequisites (on the Windows host):

1. Docker Desktop installed and running. The WSL-integration
   checkbox is no longer required: the lab talks to the Windows
   daemon directly (`docker.exe`) even with integration off.
2. The check image built locally (image name default
   `regulus-lab-check:local`):

```bash
wsl -d Ubuntu -e bash -lc 'cd "/mnt/c/Users/Andragon/Documents/GitHub/Regulus AI" && docker build -f bench/Dockerfile.lab-check -t regulus-lab-check:local .'```

The image is `golang:1.27-bookworm` plus `nodejs` and `python3`
(major-pinned by the bookworm suite), so it runs every corpus check
language: `go`, `node`, `python3` and `bash`.

Flags (on `run`, `compare`, `flow`, and `matrix` which forwards them
verbatim to each `compare`):

```bash
regulus bench lab run --agent baseline --task AT1 --container
regulus bench lab run --agent baseline --task AT1 --container --container-image regulus-lab-check:local
regulus bench lab matrix --tasks AT1,AT2 --agents baseline,anchored --container --evidence-parent .regulus/lab/matrix-c1 --resume
```

`--container` without `--container-image` defaults to
`regulus-lab-check:local`. The config records both fields, so resume
and replay treat sandbox as experiment-defining: a bare run never
reuses container evidence and vice versa. If the daemon is
unreachable the run fails closed with `infra-error` telling you to
start Docker Desktop — it never falls
back to bare silently.

Under WSL the lab keeps mounts on the Windows filesystem: the
container workdir is created under Windows Temp (resolved via
`cmd.exe` `%TEMP%` plus `wslpath -u`) and `/mnt/<letter>/rest` is
translated to `<LETTER>:/rest` for the Docker bind mount, because
`//wsl$/...` mounts arrive empty while Windows paths work. The
docker binary resolves as `REGULUS_DOCKER_BIN`, then `docker` on
`PATH`, then the Windows `docker.exe` (via `cmd.exe where docker`
plus `wslpath`); when nothing resolves the run reports
`container daemon unreachable` with the Docker Desktop hint. Inside
the container the check runs with `--user <uid>:<gid>`, `--network
none`, cwd `/work`, `FIXTURE_DIR=/work`, Go caches under `/tmp`
(`GOCACHE`, `GOMODCACHE`, `GOPATH`, `GOTMPDIR`, `HOME=/tmp`) and
`GOTOOLCHAIN=local GOPROXY=off`.

Honest limit: containerization covers the checks only. Host runs
(the agent itself) still execute on bare metal until the egress
story lands; a containerized check does not yet mean a fully
sandboxed experiment.

## Nuevos subcomandos (dic 2026)

* `bench lab matrix --tasks <t1,t2> --agents <a,b> [--evidence-parent DIR] [--resume] [--container] [--container-image IMG] [--container-host]`: corre una matriz por task con evidence-dir por task; con `--resume` salta lo ya probado.
* `bench lab ralph --tasks <t1,t2> --agents <a,b> [--promise agent:<id>|evaluable] [--max-iters N]`: reitera hasta la promise o agota intentos; reanudable vía `--resume`.
* `bench lab promote --evidence-parent <dir> --holdout-tasks <t1,t2> --agents <a,b> [--min-holdout-pass N]`: evalúa la barra de promoción (T4) sobre evidencia guardada; exit 0 PASS, 1 FAIL.
* `--container-host`: corre el headless host en Docker (auth vía `REGULUS_LAB_AUTH_MOUNT`, montado read-only); sin daemon → `LabInfraError` accionable, nunca fallback silencioso. Red del host abierta a propósito: el egress allowlist es trabajo futuro.
