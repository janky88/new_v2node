#!/usr/bin/env bash
# Noncommercial development installer. Three parameters, one pool.
set -euo pipefail
umask 077
host= id= key= mode=apply
source_commit=16d53564b10b4960acf09ca9ab03d6eef6712095
release_tag=tsubasa-preview-install-v1
repo=https://github.com/janky88/new_v2node
fail(){ echo "ERROR: $*" >&2; exit 1; }
while (($#)); do
 case "$1" in
 --api-host) [[ $# -ge 2 ]] || fail "missing API host"; host="$2";shift 2;;
 --node-id) [[ $# -ge 2 ]] || fail "missing node ID";id="$2";shift 2;;
 --api-key) [[ $# -ge 2 ]] || fail "missing installation key";key="$2";shift 2;;
 --check) mode=check;shift;;
 -h|--help) echo 'Usage: install-tsubasa-oneclick.sh --api-host HTTPS_URL --node-id ID --api-key INSTALL_KEY [--check]';exit 0;;
 *) fail "unknown argument";;
 esac
done
host="${host%/}"
[[ "$host" =~ ^https://([A-Za-z0-9.-]+|\[[0-9a-fA-F:]+\])(:[0-9]{1,5})?$ && "$id" =~ ^[1-9][0-9]{0,9}$ && "$key" =~ ^[0-9a-f]{64}$ ]] || fail "invalid HTTPS panel, node ID or installation key"
if [[ "$mode" = apply ]]; then
 [[ "$(id -u)" = 0 && "$(uname -s)" = Linux ]] || fail "run on Linux as root"
 [[ -d /run/systemd/system ]] || fail "systemd is required"
fi
case "$(uname -m)" in
 x86_64) arch=amd64;go_sha=174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91;;
 aarch64|arm64) arch=arm64;go_sha=6646f0fca41f88090aef3ebbfc2b93a80b33c329f16f8a140302809eea0ebbdb;;
 *) fail "unsupported architecture";;
esac
if [[ "$mode" = apply ]]; then
 missing=()
 command -v curl >/dev/null || missing+=(curl ca-certificates)
 command -v python3 >/dev/null || missing+=(python3)
 command -v git >/dev/null || missing+=(git)
 if (("${#missing[@]}")); then
  command -v apt-get >/dev/null || fail "install missing curl/python3/git first"
  apt-get update
  DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends "${missing[@]}"
 fi
fi
for cmd in curl python3; do command -v "$cmd" >/dev/null || fail "missing $cmd"; done
tmp="$(mktemp -d)"
trap 'rm -rf -- "$tmp"' EXIT
printf 'Authorization: Bearer %s\nAccept: application/json\n' "$key" > "$tmp/headers"
unset key
# No redirect: never forward installation credentials to a different host.
curl -fsS --proto '=https' --connect-timeout 15 --max-time 60 --header @"$tmp/headers" \
 "$host/api/v2/server/tsubasa/install?node_id=$id" -o "$tmp/config.json" || fail "panel rejected installation key or is unreachable"
rm -f "$tmp/headers"
pool="$(python3 - "$tmp/config.json" "$host" "$id" <<'PY'
import json,sys,re
p,h,first=sys.argv[1:]
with open(p) as f: c=json.load(f)
pool=c.get("PoolID");nodes=c.get("Nodes")
assert type(pool) is int and 0<pool<2**32
assert isinstance(nodes,list) and 1<=len(nodes)<=32
ids=set();keys=set()
for n in nodes:
 i,k=n.get("NodeID"),n.get("ApiKey")
 assert type(i) is int and 0<i<2**32 and i not in ids
 assert isinstance(k,str) and re.fullmatch(r"[0-9a-f]{64}",k) and k not in keys
 assert n.get("ApiHost")==h and n.get("Tsubasa") is True
 assert n.get("TrafficStateDir")==f"/opt/v2node-tsubasa-{pool}/state/{i}"
 ids.add(i);keys.add(k)
assert nodes[0]["NodeID"]==int(first)==min(ids)
print(pool)
PY
)" || fail "invalid panel configuration"
[[ "$pool" =~ ^[1-9][0-9]*$ ]] || fail "invalid pool"
echo "Panel configuration verified for pool $pool"
[[ "$mode" = apply ]] || exit 0
service="v2node-tsubasa-$pool"
dest="/opt/$service"
unit="/etc/systemd/system/$service.service"
[[ ! -e "$dest" && ! -L "$dest" && ! -e "$unit" && ! -L "$unit" ]] || fail "$service already exists; not overwritten"
for cmd in git tar sha256sum install systemctl; do command -v "$cmd" >/dev/null || fail "missing $cmd"; done
asset="v2node-tsubasa-linux-$arch.tar.gz"
release="$repo/releases/download/$release_tag"
# Prefer fixed preview release; otherwise build the exact reviewed commit with
# the verified Go toolchain in a temporary directory (no system Go replacement).
if curl -fsSL --proto '=https' --proto-redir '=https' --connect-timeout 15 --max-time 180 "$release/$asset.sha256" -o "$tmp/checksum"; then
 curl -fsSL --proto '=https' --proto-redir '=https' --connect-timeout 15 --max-time 300 "$release/$asset" -o "$tmp/$asset"
 expected="$(awk 'NR==1{print $1}' "$tmp/checksum")"
 [[ "$expected" =~ ^[0-9a-f]{64}$ ]] || fail "bad release checksum"
 printf '%s  %s\n' "$expected" "$tmp/$asset" | sha256sum -c -
 for f in v2node V2NODE-LICENSE TSUBASA-LICENSE TSUBASA-NOTICE; do tar -xOf "$tmp/$asset" "$f" > "$tmp/$f"; test -s "$tmp/$f"; done
else
 echo "Preview binary not available; compiling pinned source (may take several minutes)."
 git init -q "$tmp/source"
 git -C "$tmp/source" remote add origin "$repo.git"
 git -C "$tmp/source" fetch --depth=1 origin "$source_commit"
 git -C "$tmp/source" checkout --detach FETCH_HEAD
 [[ "$(git -C "$tmp/source" rev-parse HEAD)" = "$source_commit" ]] || fail "source commit mismatch"
 go_archive="go1.27.5.linux-$arch.tar.gz"
 curl -fsSL --proto '=https' --proto-redir '=https' --max-time 300 "https://go.dev/dl/$go_archive" -o "$tmp/$go_archive"
 printf '%s  %s\n' "$go_sha" "$tmp/$go_archive" | sha256sum -c -
 tar -xzf "$tmp/$go_archive" -C "$tmp"
 (cd "$tmp/source"; GOTOOLCHAIN=local GOMAXPROCS=2 GOEXPERIMENT=jsonv2 CGO_ENABLED=0 "$tmp/go/bin/go" build -p=2 -mod=readonly -trimpath -ldflags "-X github.com/wyx2685/v2node/cmd.version=$source_commit" -o "$tmp/v2node" .)
 cp "$tmp/source/LICENSE" "$tmp/V2NODE-LICENSE"
 cp "$tmp/source/third_party/tsubasa/LICENSE" "$tmp/TSUBASA-LICENSE"
 cp "$tmp/source/third_party/tsubasa/NOTICE" "$tmp/TSUBASA-NOTICE"
fi
chmod 0755 "$tmp/v2node"
"$tmp/v2node" version
mkdir -m 0700 "$dest"
install -m 0755 "$tmp/v2node" "$dest/v2node"
install -m 0600 "$tmp/config.json" "$dest/config.json"
for f in V2NODE-LICENSE TSUBASA-LICENSE TSUBASA-NOTICE; do install -m 0644 "$tmp/$f" "$dest/$f"; done
cat > "$unit" <<UNIT
[Unit]
Description=V2node Tsubasa pool $pool
After=network-online.target
Wants=network-online.target
[Service]
ExecStart=$dest/v2node server -c $dest/config.json --watch=false
Restart=on-failure
RestartSec=5
NoNewPrivileges=true
PrivateTmp=true
[Install]
WantedBy=multi-user.target
UNIT
chmod 0644 "$unit"
systemctl daemon-reload
systemctl enable --now "$service"
systemctl is-active --quiet "$service" || fail "service not active; inspect journalctl -u $service"
echo "Installed $service. Enable saved shards in the panel; allow their UDP ports in the firewall."
