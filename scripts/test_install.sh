#!/bin/sh
# Install a release on a clean Linux computer with Homebrew, then use it with
# the network off. Needs Docker. With --agents it also installs Claude Code and
# Codex there and checks what each would send to its model.
set -eu
agents=no
if [ "${1:-}" = --agents ]; then agents=yes; shift; fi
cd "$(dirname "$0")/.."
version=$(sed -n 's/^  "version": "\(.*\)",$/\1/p' web/package.json)
release=${1:-}
if [ -z "$release" ]; then
  release=$(mktemp -d)/release
  scripts/package.sh "$version" "$release"
fi
release=$(CDPATH='' cd -- "$release" && pwd)
image=${VBEAR_TEST_IMAGE:-ghcr.io/homebrew/brew:latest}
box="vbear-install-test-$$"
docker run --detach --rm --name "$box" --volume "$release:/release:ro" \
  --volume "$PWD/scripts/install_test:/checks:ro" "$image" sleep 1800 >/dev/null
trap 'docker stop --time 1 "$box" >/dev/null' EXIT
inside() { docker exec --env "VERSION=$version" --env "AGENTS=$agents" "$box" bash -l "$@"; }

inside /checks/install.sh
for network in $(docker inspect --format '{{range $name, $_ := .NetworkSettings.Networks}}{{$name}} {{end}}' "$box"); do
  docker network disconnect "$network" "$box"
done
echo 'The network is off.'
inside /checks/use.sh
if [ "$agents" = yes ]; then inside /checks/agents.sh; fi
echo "vbear $version passed the fresh install test."
