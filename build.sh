#!/usr/bin/env bash
# Build the Universal Pad companion for every system into dist/ (needs Go 1.22+).
#   ./build.sh
set -e
cd "$(dirname "$0")"
OUT=dist; mkdir -p $OUT
for t in linux windows darwin; do GOOS=$t go vet ./...; done
for os_arch in linux/amd64 linux/arm64 windows/amd64 darwin/amd64 darwin/arm64; do
  GOOS=${os_arch%/*}; GOARCH=${os_arch#*/}
  case $GOOS in
    windows) name="UniversalPad-windows.exe"; ld="-s -w -H windowsgui" ;;
    darwin)  name="UniversalPad-mac-$GOARCH"; ld="-s -w" ;;
    linux)   name="universalpad-linux-$GOARCH"; ld="-s -w" ;;
  esac
  CGO_ENABLED=0 GOOS=$GOOS GOARCH=$GOARCH go build -trimpath -ldflags "$ld" -o $OUT/$name .
done
# one Mac file for Intel + Apple Silicon
go run github.com/randall77/makefat@latest $OUT/UniversalPad-mac $OUT/UniversalPad-mac-amd64 $OUT/UniversalPad-mac-arm64 \
  && rm $OUT/UniversalPad-mac-amd64 $OUT/UniversalPad-mac-arm64
ls -la $OUT
