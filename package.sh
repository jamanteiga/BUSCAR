#!/bin/sh
# Empaqueta los binarios de ./dist en ./release (zip para Windows, tar.gz para el resto)
set -e
rm -rf release && mkdir -p release
for f in dist/buscar-*; do
  name=$(basename "$f"); base=${name%.exe}
  tmp=$(mktemp -d)
  case "$name" in
    *windows*) cp "$f" "$tmp/BUSCAR.exe"; cp LEEME.txt "$tmp/LEEME.txt"
               (cd "$tmp" && zip -q -9 "$OLDPWD/release/$base.zip" BUSCAR.exe LEEME.txt) ;;
    *)         cp "$f" "$tmp/buscar"; chmod +x "$tmp/buscar"; cp LEEME.txt "$tmp/LEEME.txt"
               tar -C "$tmp" -czf "release/$base.tar.gz" buscar LEEME.txt ;;
  esac
  rm -rf "$tmp"
done
(cd release && sha256sum * > SHA256SUMS.txt)
ls -l release
