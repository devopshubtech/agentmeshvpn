#!/usr/bin/env bash
# Builds all agent release artifacts into dist/release:
#   Windows  .zip  (amd64, arm64)          - agentmesh-agent.exe + install.ps1
#   macOS    .tar.gz (amd64, arm64)        - agentmesh-agent + install.sh
#   Linux    .tar.gz (amd64, arm64, armv7) - agentmesh-agent + install.sh
#   Linux    .deb / .rpm (amd64, arm64, armv7)
#   Laptop client agentmesh-connect: Windows .zip (with wintun.dll), macOS and Linux .tar.gz
#   SHA256SUMS
# Run inside golang:1.26 (see README "Release"):
#   docker run --rm -v "$PWD:/src" -w /src golang:1.26 bash scripts/build-release.sh v0.2.0
set -euo pipefail
VERSION=${1:?usage: build-release.sh vX.Y.Z}
PKGVER=${VERSION#v}
OUT=dist/release
rm -rf "$OUT" && mkdir -p "$OUT" dist/stage
export CGO_ENABLED=0 GOTOOLCHAIN=local
LDFLAGS="-s -w -X github.com/enfec/agentmesh/agents/core.Version=${PKGVER}"

command -v nfpm >/dev/null || go install github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.43.0
command -v zip >/dev/null || (apt-get update -qq && apt-get install -y -qq zip unzip >/dev/null)
command -v unzip >/dev/null || (apt-get update -qq && apt-get install -y -qq unzip >/dev/null)

build() { # goos goarch goarm pkg outname
  local goos=$1 goarch=$2 goarm=$3 pkg=$4 out=$5
  echo ">> $out"
  GOOS=$goos GOARCH=$goarch GOARM=$goarm go build -trimpath -ldflags "$LDFLAGS" -o "$out" "$pkg"
}

# ---- Windows
for arch in amd64 arm64; do
  d=dist/stage/windows-$arch && rm -rf "$d" && mkdir -p "$d"
  build windows $arch "" ./agents/windows "$d/agentmesh-agent.exe"
  cp scripts/install/install.ps1 "$d/"
  (cd "$d" && zip -q -9 "../../../$OUT/agentmesh-agent_${PKGVER}_windows_${arch}.zip" agentmesh-agent.exe install.ps1)
done

# ---- macOS + Linux tarballs
for t in darwin/amd64/ darwin/arm64/ linux/amd64/ linux/arm64/ linux/arm/7; do
  IFS=/ read -r goos goarch goarm <<<"$t"
  label=$goarch; [ "$goarch" = arm ] && label=armv7
  d=dist/stage/$goos-$label && rm -rf "$d" && mkdir -p "$d"
  pkg=./agents/linux; [ "$goos" = darwin ] && pkg=./agents/macos
  build "$goos" "$goarch" "$goarm" "$pkg" "$d/agentmesh-agent"
  cp scripts/install/install.sh "$d/"
  tar -C "$d" -czf "$OUT/agentmesh-agent_${PKGVER}_${goos}_${label}.tar.gz" agentmesh-agent install.sh
  if [ "$goos" = linux ]; then
    debarch=$goarch; rpmarch=$goarch
    case $goarch in amd64) rpmarch=x86_64;; arm64) rpmarch=aarch64;; arm) debarch=armhf; rpmarch=armv7hl;; esac
    for fmt in deb rpm; do
      arch=$debarch; [ $fmt = rpm ] && arch=$rpmarch
      mkdir -p dist/stage/pkgbin && cp "$d/agentmesh-agent" dist/stage/pkgbin/agentmesh-agent
      ARCH=$arch VERSION=$PKGVER \
        nfpm package --config packaging/linux/nfpm.yaml --packager $fmt --target "$OUT/" >/dev/null
    done
  fi
done

# ---- Laptop client (agentmesh-connect): uses an exit node from a computer,
# like the phone app. Windows needs wintun.dll (https://www.wintun.net, pinned).
WINTUN_VER=0.14.1
WINTUN_SHA256=07c256185d6ee3652e09fa55c0b673e2624b565e02c4b9091c79ca7d2f24ef51
mkdir -p dist/cache
WZ=dist/cache/wintun-$WINTUN_VER.zip
[ -s "$WZ" ] || curl -fsSL "https://www.wintun.net/builds/wintun-$WINTUN_VER.zip" -o "$WZ"
echo "$WINTUN_SHA256  $WZ" | sha256sum -c - >/dev/null || { echo "wintun checksum mismatch" >&2; exit 1; }
CLDFLAGS="-s -w -X main.Version=${PKGVER}"
for t in windows/amd64 windows/arm64 darwin/amd64 darwin/arm64 linux/amd64 linux/arm64; do
  IFS=/ read -r goos goarch <<<"$t"
  d=dist/stage/connect-$goos-$goarch && rm -rf "$d" && mkdir -p "$d"
  cp clients/desktop/README.md "$d/README.md"
  if [ "$goos" = windows ]; then
    echo ">> agentmesh-connect $t"
    GOOS=$goos GOARCH=$goarch go build -trimpath -ldflags "$CLDFLAGS" -o "$d/agentmesh-connect.exe" ./clients/desktop
    unzip -q -j -o "$WZ" "wintun/bin/$goarch/wintun.dll" "wintun/LICENSE.txt" -d "$d"
    mv "$d/LICENSE.txt" "$d/wintun-LICENSE.txt"
    (cd "$d" && zip -q -9 "../../../$OUT/agentmesh-connect_${PKGVER}_windows_${goarch}.zip" agentmesh-connect.exe wintun.dll wintun-LICENSE.txt README.md)
    # Version-less copy: the dashboard links releases/latest/download/<this name>.
    cp "$OUT/agentmesh-connect_${PKGVER}_windows_${goarch}.zip" "$OUT/agentmesh-connect_windows_${goarch}.zip"
  else
    echo ">> agentmesh-connect $t"
    GOOS=$goos GOARCH=$goarch go build -trimpath -ldflags "$CLDFLAGS" -o "$d/agentmesh-connect" ./clients/desktop
    tar -C "$d" -czf "$OUT/agentmesh-connect_${PKGVER}_${goos}_${goarch}.tar.gz" agentmesh-connect README.md
    cp "$OUT/agentmesh-connect_${PKGVER}_${goos}_${goarch}.tar.gz" "$OUT/agentmesh-connect_${goos}_${goarch}.tar.gz"
  fi
done

# ---- Android control app (built separately with the android-build image)
if [ -f dist/agentmesh-control.apk ]; then
  cp dist/agentmesh-control.apk "$OUT/agentmesh-control.apk"
  cp dist/agentmesh-control-v*.apk "$OUT/" 2>/dev/null || true
fi

cp scripts/install/install.sh scripts/install/install.ps1 "$OUT/"
(cd "$OUT" && sha256sum -- * | grep -v SHA256SUMS > SHA256SUMS)
rm -rf dist/stage
ls -lh "$OUT"
