#!/bin/sh
# Build every file of a release from one commit: the source archive that
# Homebrew uses, a program for each platform, checksums and the formula.
set -eu
version=${1:-}
version=${version#v}
out=${2:-build/release}
commit=${3:-HEAD}
if ! printf '%s' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$'; then
  echo 'Usage: scripts/package.sh VERSION [NEW_FOLDER] [COMMIT]' >&2
  exit 2
fi
cd "$(dirname "$0")/.."
commit=$(git rev-parse --verify "$commit^{commit}")
date=$(git show -s --format=%cI "$commit")
if [ -e "$out" ]; then
  echo "$out already exists. Move it or choose another folder." >&2
  exit 1
fi
mkdir -p "$out"
out=$(CDPATH='' cd -- "$out" && pwd)
work=$(mktemp -d)

# archive FOLDER NAME FORMAT FILE packs a folder the same way on every computer.
archive() {
  (
    export GIT_DIR="$work/$2.git" GIT_WORK_TREE="$work/$1"
    cd "$GIT_WORK_TREE"
    git init -q
    git add -Af -- . ':(exclude)web/node_modules'
    git archive --format="$3" --prefix="$2/" --mtime="$date" -o "$out/$4" "$(git write-tree)"
  )
}

mkdir "$work/source"
git archive "$commit" | tar -xf - -C "$work/source"
(
  cd "$work/source/web"
  npm ci --silent --no-audit --no-fund
  npm run build --silent
)
for file in index.html NOTICE.txt; do
  test -s "$work/source/web/dist/$file" || { echo "The editor build has no $file" >&2; exit 1; }
done
archive source "vbear-$version" tar.gz "vbear_${version}_source.tar.gz"

for platform in darwin/arm64 darwin/amd64 linux/arm64 linux/amd64 windows/arm64 windows/amd64; do
  os=${platform%/*}
  arch=${platform#*/}
  name="vbear_${version}_${os}_${arch}"
  program=vbear
  format=tar.gz
  if [ "$os" = windows ]; then
    program=vbear.exe
    format=zip
  fi
  mkdir "$work/$name"
  (
    cd "$work/source"
    CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$work/$name/$program" ./cmd/vbear
  )
  cp "$work/source/LICENSE" "$work/source/README.md" "$work/source/web/dist/NOTICE.txt" "$work/$name/"
  archive "$name" "$name" "$format" "$name.$format"
done

(
  cd "$out"
  if command -v sha256sum >/dev/null 2>&1; then sha256sum vbear_*; else shasum -a 256 vbear_*; fi > checksums.txt
)
sum=$(awk -v name="vbear_${version}_source.tar.gz" '$2 == name { print $1 }' "$out/checksums.txt")
sed -e "s/@VERSION@/$version/g" -e "s/@SHA256@/$sum/g" "$work/source/packaging/homebrew/vbear.rb.tmpl" > "$out/vbear.rb"
echo "Built vbear $version from $(git rev-parse --short "$commit") in $out"
echo "Its working files are in $work"
