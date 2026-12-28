#!/bin/sh
# Wrap a vbear program in an app for this Mac without touching other installs.
set -eu
if [ "$#" -ne 2 ] || [ "$(uname -s)" != Darwin ]; then
  echo 'Usage on macOS: scripts/package_local_app.sh VBEAR_BINARY NEW_APP_PATH' >&2
  exit 2
fi
binary=$1
app=$2
test -x "$binary"
version=$("$binary" version | sed 's/^vbear //')
case "$version" in
  ''|*[!0-9A-Za-z.-]*) echo "Unexpected version: $version" >&2; exit 1 ;;
esac
if [ -e "$app" ] || [ -L "$app" ]; then
  echo "App path already exists: $app" >&2
  exit 1
fi
parent=$(dirname "$app")
mkdir -p "$parent"
stage=$(mktemp -d "$parent/.vbear-package.XXXXXX")
bundle="$stage/vbear.app"
mkdir -p "$bundle/Contents/MacOS"
cp "$binary" "$bundle/Contents/MacOS/vbear"
script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
# Without a target, an older Xcode can ask for a newer macOS than this one.
xcrun swiftc -O -target "$(uname -m)-apple-macosx12.0" -framework AppKit "$script_dir/../packaging/macos/LibraryApp.swift" -o "$bundle/Contents/MacOS/library"
mkdir -p "$bundle/Contents/Resources" "$stage/AppIcon.iconset"
for size in 16 32 128 256 512; do
  for scale in 1 2; do
    name="icon_${size}x${size}"
    [ "$scale" = 1 ] || name="$name@2x"
    pixels=$((size * scale))
    sips -z "$pixels" "$pixels" "$script_dir/../packaging/macos/AppIcon.png" --out "$stage/AppIcon.iconset/$name.png" >/dev/null
  done
done
iconutil -c icns "$stage/AppIcon.iconset" -o "$bundle/Contents/Resources/AppIcon.icns"
rm -r "$stage/AppIcon.iconset"
cat > "$bundle/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleExecutable</key><string>library</string>
  <key>CFBundleIdentifier</key><string>com.vbear.harness-library</string>
  <key>CFBundleIconFile</key><string>AppIcon</string>
  <key>CFBundleName</key><string>vbear</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>$version</string>
</dict></plist>
PLIST
plutil -lint "$bundle/Contents/Info.plist" >/dev/null
codesign --force --sign - "$bundle/Contents/MacOS/vbear" >/dev/null
codesign --force --sign - "$bundle" >/dev/null
codesign --verify --strict "$bundle"
mv "$bundle" "$app"
rmdir "$stage"
echo "$app"
