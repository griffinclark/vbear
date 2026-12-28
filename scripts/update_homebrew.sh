#!/bin/sh
# Open a pull request that moves the Homebrew formula to a published release.
set -eu
version=${1:-}
version=${version#v}
if ! printf '%s' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$'; then
  echo 'Usage: scripts/update_homebrew.sh VERSION' >&2
  exit 2
fi
repo=$(CDPATH='' cd -- "$(dirname "$0")/.." && pwd)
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
if git ls-remote --exit-code --heads origin "$branch" >/dev/null; then
  # An earlier try pushed the branch and then failed.
  git switch --quiet "$branch"
  cmp "$work/vbear.rb" Formula/vbear.rb
else
  # The commit is public, so it uses the name and address of this checkout.
  for key in user.name user.email; do
    if value=$(git -C "$repo" config "$key"); then git config "$key" "$value"; fi
  done
  git switch --quiet -c "$branch"
  cp "$work/vbear.rb" Formula/vbear.rb
  git add Formula/vbear.rb
  git commit --quiet -m "vbear $version"
  git push --quiet origin "$branch"
fi
gh pr create --repo "$tap" --head "$branch" --title "vbear $version" \
  --body "Release notes: https://github.com/griffinclark/vbear/releases/tag/v$version"
