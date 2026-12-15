#!/bin/sh
# Compila BUSCAR para todas las plataformas en ./dist
# Uso: ./build.sh            (todas)
#      ./build.sh windows/amd64 linux/amd64
set -e
VERSION=${VERSION:-$(cat VERSION 2>/dev/null || echo dev)}
TARGETS=${*:-"windows/amd64 windows/arm64 linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 freebsd/amd64"}
mkdir -p dist
for t in $TARGETS; do
  os=${t%/*}; arch=${t#*/}; ext=""; extra=""
  if [ "$os" = windows ]; then ext=".exe"; extra="-H=windowsgui"; fi
  echo "→ $os/$arch ($VERSION)"
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath \
    -ldflags "-s -w $extra -X github.com/jamanteiga/buscar/internal/server.Version=$VERSION" \
    -o "dist/buscar-$os-$arch$ext" ./cmd/buscar
done
