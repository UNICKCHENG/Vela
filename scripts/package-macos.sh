#!/bin/sh
# Build a drag-to-install disk image from the verified native app.
set -eu
cd "$(dirname "$0")/.."
app=build/Vela.app
version=$(sh scripts/version.sh)
arch=$(lipo -archs "$app/Contents/MacOS/Vela")
name="Vela-$version-macOS-$arch.dmg"
stage=$(mktemp -d "$PWD/build/.dmg-XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT
mkdir "$stage/volume"
ditto "$app" "$stage/volume/Vela.app"
ln -s /Applications "$stage/volume/Applications"
codesign --verify --strict "$stage/volume/Vela.app"
hdiutil create -quiet -volname Vela -srcfolder "$stage/volume" -fs HFS+ -format UDZO "$stage/$name"
hdiutil verify -quiet "$stage/$name"
mv "$stage/$name" "build/$name"
cd build
shasum -a 256 "$name" > "$name.sha256"
shasum -a 256 -c "$name.sha256"
ls -lh "$name"
