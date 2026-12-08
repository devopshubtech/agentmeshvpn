#!/usr/bin/env bash
# Builds AgentMesh Connect (the laptop client) for Windows, macOS and Linux into
# infrastructure/docker/downloads/, which the dashboard serves at /downloads/.
# The page people open from a connect link then downloads it from this server.
set -euo pipefail
cd "$(dirname "$0")/.."
OUT=infrastructure/docker/downloads
VER=${VERSION:-$(git describe --tags --always 2>/dev/null || echo dev)}
WINTUN_VER=0.14.1
WINTUN_SHA256=07c256185d6ee3652e09fa55c0b673e2624b565e02c4b9091c79ca7d2f24ef51
mkdir -p "$OUT" dist/cache
WZ=dist/cache/wintun-$WINTUN_VER.zip
[ -s "$WZ" ] || curl -fsSL "https://www.wintun.net/builds/wintun-$WINTUN_VER.zip" -o "$WZ"
if command -v sha256sum >/dev/null; then sum="sha256sum"; else sum="shasum -a 256"; fi
echo "$WINTUN_SHA256  $WZ" | $sum -c - >/dev/null || { echo "wintun checksum mismatch" >&2; exit 1; }
T=$(mktemp -d)
trap 'rm -rf "$T"' EXIT
for t in windows/amd64 windows/arm64 darwin/amd64 darwin/arm64 linux/amd64 linux/arm64; do
  os=${t%/*} arch=${t#*/} d=$T/$os-$arch
  mkdir -p "$d" && cp clients/desktop/README.md "$d/"
  echo ">> agentmesh-connect $t"
  if [ "$os" = windows ]; then
    GOOS=$os GOARCH=$arch CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.Version=$VER" -o "$d/agentmesh-connect.exe" ./clients/desktop
    unzip -q -j -o "$WZ" "wintun/bin/$arch/wintun.dll" "wintun/LICENSE.txt" -d "$d"
    mv "$d/LICENSE.txt" "$d/wintun-LICENSE.txt"
    rm -f "$OUT/agentmesh-connect_${os}_$arch.zip"
    (cd "$d" && zip -q -9 "$OLDPWD/$OUT/agentmesh-connect_${os}_$arch.zip" agentmesh-connect.exe wintun.dll wintun-LICENSE.txt README.md)
  else
    GOOS=$os GOARCH=$arch CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.Version=$VER" -o "$d/agentmesh-connect" ./clients/desktop
    tar -C "$d" -czf "$OUT/agentmesh-connect_${os}_$arch.tar.gz" agentmesh-connect README.md
  fi
done
ls -lh "$OUT"
