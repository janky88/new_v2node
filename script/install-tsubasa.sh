#!/usr/bin/env bash
# Install only a reviewed, pinned release. No package-manager or service actions.
set -euo pipefail
mode=check repo= tag= sha= dest=
while [[ $# -gt 0 ]]; do
 case "$1" in
 --repo) repo="${2:?repo}"; shift 2;;
 --tag) tag="${2:?tag}"; shift 2;;
 --sha256) sha="${2:?sha256}"; shift 2;;
 --install-dir) dest="${2:?directory}"; shift 2;;
 --apply) mode=apply;shift;;
 *) echo "Unknown argument: $1" >&2;exit 2;;
 esac
done
[[ "$repo" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ && "$tag" =~ ^[A-Za-z0-9_.-]+$ && "$sha" =~ ^[0-9a-fA-F]{64}$ && "$dest" = /* && "$dest" != / ]] || { echo 'Require --repo OWNER/REPO --tag TAG --sha256 HEX --install-dir /absolute/dir [--apply]';exit 2; }
case "$(uname -m)" in x86_64) arch=amd64;; aarch64) arch=arm64;; *) echo unsupported architecture;exit 2;; esac
[[ "$(uname -s)" = Linux ]] || exit 2
asset="v2node-tsubasa-linux-$arch.tar.gz"
echo "Preflight: $repo/$tag $asset to $dest (config/services untouched)"
[[ "$mode" = apply ]] || exit 0
[[ -d "$dest" && ! -L "$dest" && ! -L "$dest/v2node" ]] || { echo "Create a trusted install dir first; no symlinks";exit 2; }
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
curl --fail --show-error --silent --location --proto '=https' --max-time 180 "https://github.com/$repo/releases/download/$tag/$asset" -o "$tmp/asset.tar.gz"
printf '%s  %s\n' "$sha" "$tmp/asset.tar.gz" | sha256sum -c -
for name in v2node V2NODE-LICENSE TSUBASA-LICENSE TSUBASA-NOTICE; do tar -xOf "$tmp/asset.tar.gz" "$name" > "$tmp/$name"; done
test -s "$tmp/v2node"
if [[ -e "$dest/v2node" ]]; then
 backup="$dest/v2node.previous.$(date -u +%Y%m%dT%H%M%SZ)"
 cp -p -- "$dest/v2node" "$backup"
 echo "Rollback copy: $backup"
fi
install -m 0755 "$tmp/v2node" "$dest/.v2node.new"
for name in V2NODE-LICENSE TSUBASA-LICENSE TSUBASA-NOTICE; do install -m 0644 "$tmp/$name" "$dest/$name"; done
mv -f "$dest/.v2node.new" "$dest/v2node"
echo "Binary installed; no daemon restarted. Verify separately."
