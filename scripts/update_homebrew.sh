#!/bin/sh
# Open a pull request that moves the Homebrew formula to a published release.
set -eu
version=${1:-}
version=${version#v}
if ! printf '%s' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$'; then
  echo 'Usage: scripts/update_homebrew.sh VERSION' >&2
  exit 2
fi
tap=griffinclark/homebrew-tap
branch="vbear-$version"
if [ "$(gh release view "v$version" --repo griffinclark/vbear --json isDraft --jq .isDraft)" != false ]; then
  echo "Publish the v$version release first." >&2
  exit 1
fi
work=$(mktemp -d)
gh release download "v$version" --repo griffinclark/vbear --pattern vbear.rb --dir "$work"
gh repo clone "$tap" "$work/tap" -- --quiet
cd "$work/tap"
git switch --quiet -c "$branch"
cp "$work/vbear.rb" Formula/vbear.rb
git add Formula/vbear.rb
git commit --quiet -m "vbear $version"
git push --quiet origin "$branch"
gh pr create --repo "$tap" --head "$branch" --title "vbear $version" \
  --body "Release notes: https://github.com/griffinclark/vbear/releases/tag/v$version"
