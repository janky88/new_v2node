#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
version="$(git rev-parse --short HEAD)"
arch="$(go env GOARCH)"
[[ "$(go env GOOS)" = linux && "$arch" =~ ^(amd64|arm64)$ ]] || { echo 'Linux amd64/arm64 build only'; exit 2; }
dir="$(mktemp -d)"
trap 'rm -rf "$dir"' EXIT
mkdir -p dist
GOEXPERIMENT=jsonv2 CGO_ENABLED=0 go build -trimpath -ldflags "-X github.com/wyx2685/v2node/cmd.version=$version" -o "$dir/v2node" .
cp LICENSE "$dir/V2NODE-LICENSE"
cp third_party/tsubasa/LICENSE "$dir/TSUBASA-LICENSE"
cp third_party/tsubasa/NOTICE "$dir/TSUBASA-NOTICE"
asset="v2node-tsubasa-linux-$arch.tar.gz"
tar -czf "dist/$asset" -C "$dir" v2node V2NODE-LICENSE TSUBASA-LICENSE TSUBASA-NOTICE
(cd dist; sha256sum "$asset" > "$asset.sha256")
echo "Built dist/$asset"
