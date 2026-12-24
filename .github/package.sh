#!/usr/bin/env bash
# Builds one release archive, and .deb and .rpm packages for Linux:
# .github/package.sh VERSION GOOS GOARCH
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
CGO_ENABLED=$cgo GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=$version" -o "dist/$name/$exe" .
cp README.md LICENSE THIRD_PARTY_NOTICES.txt "dist/$name/"
cp -R skills/nbcli "dist/$name/skills/"

if [ "$os" = linux ]; then
  # Packages need a number as version, which a test build does not have.
  case $version in
    v[0-9]*) PKG_VERSION=${version#v} ;;
    *) PKG_VERSION=0.0.0 ;;
  esac
  export PKG_VERSION PKG_ARCH=$arch PKG_DIR=dist/$name
  for format in deb rpm; do
    GOTOOLCHAIN=auto go run github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.49.2 \
      package --config .github/nfpm.yaml --packager "$format" --target dist/
  done
fi

cd dist
if [ "$os" = windows ]; then
  zip -qr "$name.zip" "$name"
else
  tar -czf "$name.tar.gz" "$name"
fi
rm -r "$name"
