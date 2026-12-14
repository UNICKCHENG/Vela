#!/bin/sh
# Resolve the same version for the binary and the installer, including prereleases.
set -eu
cd "$(dirname "$0")/.."
version=$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "packaging/macos/Info.plist")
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
printf '%s\n' "$version"
