#!/usr/bin/env bash
set -euo pipefail

version=${1:-dev}
mkdir -p dist
for target in linux-amd64 linux-arm64 darwin-amd64 darwin-arm64 windows-amd64; do
    suffix=
    if [[ $target == windows-* ]]; then suffix=.exe; fi
    echo "Building $target"
    CGO_ENABLED=0 GOOS=${target%-*} GOARCH=${target#*-} \
        go build -trimpath -ldflags "-s -w -X github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/server.Version=$version" \
        -o "dist/llm-wiki-mcp-$target$suffix" ./cmd/llm-wiki-mcp
done
