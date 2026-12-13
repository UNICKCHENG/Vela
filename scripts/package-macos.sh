#!/bin/sh
# Build a drag-to-install disk image from the verified native app.
set -eu
cd "$(dirname "$0")/.."
app=build/Vela.app
version=$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$app/Contents/Info.plist")
if [ "$version" != "$(plutil -extract version raw -o - mygo.json)" ]; then
    echo "The macOS and MyGo versions must match." >&2
    exit 1
fi
if [ -n "${RELEASE_TAG:-}" ]; then
    # Apple requires a numeric bundle version even for prerelease builds.
    if ! printf '%s\n' "$RELEASE_TAG" | grep -Eq '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-(alpha|beta|rc)\.(0|[1-9][0-9]*))?$' ||
        [ "${RELEASE_TAG%%-*}" != "v$version" ]; then
        echo "Expected v$version or a numbered alpha, beta or rc tag for this version." >&2
        exit 1
    fi
    version=${RELEASE_TAG#v}
fi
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
