# Runs inside the test container, with the network off. A stand-in for each
# model service saves what the agent sends, so no account is needed.
set -euo pipefail
fail() { echo "FAILED: $*" >&2; exit 1; }
has() { grep -qF -- "$2" <<<"$1" || fail "expected \"$2\" in: $1"; }
project="$HOME/agent test"
mkdir -p "$project" "$HOME/.codex" "$HOME/.claude"
printf '# My own rules\n' >"$HOME/.codex/AGENTS.md"
printf '{"theme":"dark"}\n' >"$HOME/.claude/settings.json"
cd "$project"
git init -q
out=$(vbear init --yes)
echo "$out"
has "$out" 'Connected Claude Code.'
has "$out" 'Connected Codex.'
has "$(head -1 "$HOME/.codex/AGENTS.md")" '# My own rules'
grep -q '"theme": *"dark"' "$HOME/.claude/settings.json" || fail 'init replaced the Claude settings'
again=$(vbear init --yes)
has "$again" 'Claude Code is already connected.'
has "$again" 'Codex is already connected.'
grep -rq "$(brew --prefix)/bin/vbear" "$HOME/.local/share/vbear/agent-integration" || fail 'the plugin does not use the path that survives an upgrade'
if grep -rq '/Cellar/' "$HOME/.local/share/vbear/agent-integration"; then fail 'the plugin points at one version of vbear'; fi

node /checks/model.mjs "$HOME/requests.log" >"$HOME/model.log" &
model=$!
for _ in $(seq 50); do grep -q ready "$HOME/model.log" && break; sleep 0.1; done
question='Which vbear harness is active here?'
seen() { grep -F "$question" "$HOME/requests.log" | grep -F "$1" | grep -F "$2" >/dev/null || fail "$1 did not send $2"; }

ANTHROPIC_BASE_URL=http://127.0.0.1:8199 ANTHROPIC_API_KEY=not-a-key CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1 \
  timeout 90 claude --print "$question" </dev/null
seen /v1/messages 'Active personal harness: My harness | 1.0.0'
seen /v1/messages 'vbear-config'
echo 'ok  a new Claude Code chat gets the harness name, version and commands'

NOT_A_KEY=not-a-key timeout 90 codex exec -c model_provider=test -c model=test \
  -c 'model_providers.test={name="test",base_url="http://127.0.0.1:8199/v1",env_key="NOT_A_KEY",wire_api="responses"}' "$question" </dev/null
seen /v1/responses 'My harness'
seen /v1/responses '1.0.0'
seen /v1/responses 'vbear-config'
echo 'ok  a new Codex chat gets the harness name, version and commands'
kill "$model"
