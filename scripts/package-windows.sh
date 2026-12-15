#!/bin/sh
# Name the Windows executables for release, with their checksums and license notices.
set -eu
cd "$(dirname "$0")/../build"
version=$(sh ../scripts/version.sh)
for arch in x64:amd64 arm64:arm64; do
    name="Vela-$version-Windows-${arch%%:*}.exe"
    cp "windows-${arch#*:}/Vela.exe" "$name"
    shasum -a 256 "$name" > "$name.sha256"
    ls -lh "$name"
done
cat LICENSE NOTICE.txt THIRD_PARTY.txt > "Vela-$version-Windows-notices.txt"
