#!/bin/sh
# Compila BUSCAR para todas las plataformas en ./dist
set -e
VERSION=${VERSION:-1.0.0}
mkdir -p dist
for t in windows/amd64 windows/arm64 linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 freebsd/amd64 openbsd/amd64; do
  os=${t%/*}; arch=${t#*/}; ext=""; [ "$os" = windows ] && ext=".exe"
  echo "→ $os/$arch"
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w" -o "dist/buscar-$os-$arch$ext" ./cmd/buscar
done
