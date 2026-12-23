#!/usr/bin/env bash
# Builds one release archive: .github/package.sh VERSION GOOS GOARCH
set -euo pipefail
version=$1 os=$2 arch=$3

# Bluetooth on macOS needs cgo; elsewhere the program is self-contained.
cgo=0 exe=nbcli label=$os
case $os in
  darwin) cgo=1 label=macos ;;
  windows) exe=nbcli.exe ;;
esac

name=nbcli-$version-$label-$arch
mkdir -p "dist/$name/skills"
CGO_ENABLED=$cgo GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w" -o "dist/$name/$exe" .
cp README.md LICENSE THIRD_PARTY_NOTICES.txt "dist/$name/"
cp -R skills/nbcli "dist/$name/skills/"

cd dist
if [ "$os" = windows ]; then
  zip -qr "$name.zip" "$name"
else
  tar -czf "$name.tar.gz" "$name"
fi
rm -r "$name"
