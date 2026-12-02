#!/usr/bin/env bash
# Run Agent Lab inside WSL, where the suite can actually execute.
#
# Why this script exists:
#   * Smart App Control on the Windows host blocks every freshly built PE, so the
#     suite and any headless agent must run in WSL.
#   * scripts/regulus-wsl.sh does not put $HOME/.local/bin on PATH, and that is where
#     opencode - the only host verified as measured-host - lives.
#   * A lab run spends real model calls. Starting one without a provider configured
#     wastes the run and yields no token counts, so the preflight refuses first.
#
# The preflight is a short single-line script on purpose: a multi-line script with a
# heredoc gets mangled crossing wsl.exe, and a mangled preflight that silently passes
# is worse than none. The long guidance lives in docs/agent-lab-setup.md.
#
# Usage:
#   scripts/lab-wsl.sh --check
#   scripts/lab-wsl.sh bench agent-tasks --dry-run --split exploration
#   scripts/lab-wsl.sh bench agent-tasks --task AT1 --reps 1 --budget-s 120 --evidence-dir .regulus/lab/at1
set -euo pipefail

DISTRO="${REGULUS_WSL_DISTRO:-Ubuntu}"

if ! wsl.exe -l -q 2>/dev/null | tr -d '\0\r' | grep -qx "$DISTRO"; then
	echo "lab-wsl: distro '$DISTRO' is not installed (wsl -l -q)" >&2
	exit 2
fi

cd "$(dirname "$0")/.."
if ! repo_root="$(pwd -W 2>/dev/null)"; then
	echo "lab-wsl: run this from Git Bash or WSL (pwd -W unavailable)" >&2
	exit 2
fi

check_only=0
dry_run=0
args=()
for arg in "$@"; do
	case "$arg" in
	--check) check_only=1 ;;
	--dry-run) dry_run=1; args+=("$arg") ;;
	*) args+=("$arg") ;;
	esac
done

# --dry-run makes no model calls: it validates the corpus and splits and lists the
# selection. Requiring a credential for it would hide the only path that works before
# a backend exists.
require_auth=1
[ "$dry_run" -eq 1 ] && require_auth=0

status=0
wsl.exe -d "$DISTRO" -e bash -lc 'export PATH="$HOME/.local/bin:$PATH"; cd "$(wslpath -a "$1")" || exit 2; command -v opencode >/dev/null 2>&1 || { echo "host      MISSING opencode"; exit 3; }; echo "host      opencode $(opencode --version 2>/dev/null | head -n1)"; if [ -s "$HOME/.local/share/opencode/auth.json" ]; then echo "auth      $HOME/.local/share/opencode/auth.json"; elif env | grep -qiE "^(ANTHROPIC|OPENAI|GEMINI|OPENROUTER|DEEPSEEK|MISTRAL|GROQ|XAI)_?[A-Z_]*="; then echo "auth      provider key in environment"; elif opencode auth list 2>/dev/null | grep -qi "stored"; then echo "auth      stored via opencode ($(opencode auth list 2>/dev/null | grep -ci stored) integration(s))"; elif [ "${2:-1}" = "1" ]; then echo "auth      MISSING no provider credential"; exit 3; else echo "auth      not configured (not required for --dry-run)"; fi; echo "splits    $(test -f bench/agent-splits-v3.json && echo present || echo MISSING)"' _ "$repo_root" "$require_auth" || status=$?

if [ "$status" -ne 0 ]; then
	cat >&2 <<'MSG'

lab-wsl: a lab run needs a model backend. Two ways, neither needs Administrator:

  1. Interactive login, one time, keeps a credential on this user account:
       wsl -d Ubuntu -e bash -lc 'opencode auth login'

  2. A local OpenAI-compatible server, no cloud key: start it on the Windows host
     (LM Studio, llama.cpp --server, ollama) and point opencode at it in
     ~/.config/opencode/opencode.json with a provider whose baseURL is the Windows
     host address. Inside WSL, reach it with:
       ip route show default | awk '{print $3}'
     127.0.0.1 inside WSL is WSL itself, not Windows.

Details and the smoke-run commands: docs/agent-lab-setup.md
MSG
	exit "$status"
fi

if [ "$check_only" -eq 1 ]; then
	echo "lab-wsl: environment ready"
	exit 0
fi

if [ ${#args[@]} -eq 0 ]; then
	echo "usage: lab-wsl.sh [--check] [regulus arguments...]" >&2
	exit 2
fi

# regulus-wsl.sh is a Windows-side script (it calls wsl.exe itself), so the delegation
# happens here rather than inside WSL. opencode reaches the run through the distro
# profile: see docs/agent-lab-setup.md, which records the one-line PATH entry and how to
# remove it.
exec bash scripts/regulus-wsl.sh "${args[@]}"
