#!/bin/bash
set -euo pipefail

# Builds a static binary for each platform into dist/, with a checksums file beside them.

mkdir -p dist
for platform in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64; do
  os=${platform%/*}
  arch=${platform#*/}
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -o "dist/tmux-claude-tabs-$os-$arch" .
done

(cd dist && sha256sum tmux-claude-tabs-* > checksums.txt)
