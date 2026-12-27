# Runs inside the test container, with the network off.
set -euo pipefail
fail() { echo "FAILED: $*" >&2; exit 1; }
has() { grep -qF -- "$2" <<<"$1" || fail "expected \"$2\" in: $1"; }
field() { sed -n "s/.*\"$1\": *\"\([^\"]*\)\".*/\1/p" | head -1; }
state() { find "$1" -type f ! -name '*.lock' -print0 | sort -z | xargs -0 sha256sum; }
if curl --silent --max-time 5 https://github.com >/dev/null; then fail 'the network is still on'; fi

export VBEAR_DATA_DIR="$HOME/basic test/data" CLAUDE_CONFIG_DIR="$HOME/basic test/claude" CODEX_HOME="$HOME/basic test/codex"
project="$HOME/basic test/Zoë's project"
mkdir -p "$project"
cd "$project"
git init -q
has "$(vbear version)" "vbear $VERSION"

first=$(vbear init </dev/null)
has "$first" 'Created your harness from the starter (2 rule files, 3 skills).'
has "$first" "Registered Zoë's project."
before=$(state "$VBEAR_DATA_DIR")
has "$(vbear init </dev/null)" "Zoë's project is already registered."
[ "$before" = "$(state "$VBEAR_DATA_DIR")" ] || fail 'a second init changed something'
has "$(vbear harness context .)" 'Active personal harness: My harness | 1.0.0'
echo 'ok  init, and init again'

vbear harness ui --no-open >"$HOME/ui.log" 2>&1 &
server=$!
for _ in $(seq 50); do grep -q 'http://' "$HOME/ui.log" && break; sleep 0.1; done
link=$(grep -o 'http://[^ ]*' "$HOME/ui.log")
origin=${link%/open*}
ask() { curl --silent --fail-with-body --cookie "$HOME/cookies" --cookie-jar "$HOME/cookies" "$@"; }
has "$(ask --location "$link")" '<div id="root">'
script=$(ask "$origin/" | grep -o '/assets/[^"]*\.js' | head -1)
ask --output "$HOME/editor.js" "$origin$script"
[ "$(wc -c <"$HOME/editor.js")" -gt 100000 ] || fail 'the editor has no script'
has "$(ask "$origin/NOTICE.txt")" 'react-dom'
[ "$(curl --silent --output /dev/null --write-out '%{http_code}' "$origin/")" = 401 ] || fail 'the editor answers without its private link'
old=$(vbear --json harness status | field primary)
ask "$origin/api/v1/harness-library/releases/$old" |
  sed -e 's/"version":"1.0.0"/"version":"1.1.0"/' -e "s/^/{\"base\":\"$old\",\"release\":/" -e 's/$/}/' >"$HOME/edit.json"
new=$(ask --header 'Content-Type: application/json' --data-binary @"$HOME/edit.json" "$origin/api/v1/harness-library/releases" | field digest)
[ -n "$new" ] && [ "$new" != "$old" ] || fail 'the editor did not publish'
ask --header 'Content-Type: application/json' --data "{\"base\":\"$old\",\"digest\":\"$new\"}" "$origin/api/v1/harness-library/primary" >/dev/null
kill "$server"
has "$(vbear harness context .)" 'My harness | 1.1.0'
echo 'ok  the editor opens, publishes and is private'

vbear harness export "$HOME/saved.json" "$new" >/dev/null
VBEAR_DATA_DIR="$HOME/other computer" vbear harness import "$HOME/saved.json" >/dev/null
[ "$(VBEAR_DATA_DIR="$HOME/other computer" vbear --json harness status | field primary)" = "$new" ] || fail 'the moved harness has another digest'
pinned="$HOME/basic test/pinned"
git init -q "$pinned"
vbear harness install "$pinned" >/dev/null
vbear harness verify "$pinned" >/dev/null
before=$(state "$pinned/.vbear")
has "$(cd "$pinned" && vbear init </dev/null)" 'pinned is pinned to harness release 1.1.0'
[ "$before" = "$(state "$pinned/.vbear")" ] || fail 'init changed a pinned project'
vbear harness rollback "$pinned" >/dev/null
[ ! -e "$pinned/.vbear/harness.json" ] || fail 'rollback left the pin'
echo 'ok  export, import, install, verify, rollback'

clash="$HOME/basic test/clash"
mkdir -p "$clash/.claude/skills/fix-a-bug"
git init -q "$clash"
printf -- '---\nname: fix-a-bug\ndescription: Ours.\n---\nOurs.\n' >"$clash/.claude/skills/fix-a-bug/SKILL.md"
if out=$(cd "$clash" && vbear init </dev/null 2>&1); then fail 'init accepted two skills with one name'; fi
has "$out" "$clash/.claude/skills/fix-a-bug/SKILL.md"
if out=$(vbear login 2>&1); then fail 'login still works'; fi
has "$out" 'moving-a-harness.md'
echo 'ok  name clashes and removed commands are explained'
