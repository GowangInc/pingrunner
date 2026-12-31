#!/bin/bash
# Stage the pinned module graph outside the checkout. Never edit the module cache.
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
source tools/upstreams.lock
root=$PWD
cache=$(realpath "${1:?Build cache required}")
mode=${2:-lab}
export GOTOOLCHAIN=$MOBILE_GO GOFLAGS=-buildvcs=false GOWORK=off
export PATH="$(go env GOROOT)/bin:$PATH"
go mod verify
parser=$(go list -m -f '{{.Path}}@{{.Version}}' gopkg.in/yaml.v3)
module=$(go mod download -json "github.com/sagernet/sing-box@v$SING_BOX_VERSION" | python3 -c 'import json,sys; m=json.load(sys.stdin); assert m["Sum"]==sys.argv[1]; print(m["Dir"])' "$SING_BOX_MODULE_SUM")
work=$(mktemp -d "$cache/$mode.XXXXXXXX")
cp -a "$module/." "$work/"
chmod u+w "$work" "$work/experimental" "$work/experimental/libbox" "$work/go.mod" "$work/go.sum"
mkdir -p "$work/pingrunner/"{engine,desktop,cmd/core,checks}
cp -r go.mod go.sum policy updates "$work/pingrunner/"
cp desktop/discover.go "$work/pingrunner/desktop/"
cp checks/*.go checks/routes.json "$work/pingrunner/checks/"
if [[ $mode != lab ]]; then
  data="$cache/cn-$GEO_COMMIT.list"
  if [[ ! -f $data ]]; then
    curl --proto '=https' --fail --silent --show-error --max-time 60 \
      "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/$GEO_COMMIT/geo/geoip/cn.list" -o "$work/cn.list"
    printf '%s  %s\n' "$GEO_SHA256" "$work/cn.list" | sha256sum -c -
    install -m 600 "$work/cn.list" "$data"
  fi
  cp "$data" "$work/pingrunner/engine/cn.list"
  printf '%s  %s\n' "$GEO_SHA256" "$work/pingrunner/engine/cn.list" | sha256sum -c -
  cp engine/*.go "$work/pingrunner/engine/"
  cp cmd/core/main.go "$work/pingrunner/cmd/core/"
fi
cd "$work"
# Verify the downloaded graph before adding the local source module, which
# has no module-cache zip. Keep the replacement relative even with -trimpath.
go mod verify
go mod edit -require="$parser" -require=pingrunner@v0.0.0 -replace=pingrunner=./pingrunner
tags=pingrunner,with_utls,with_gvisor
ldflags="-s -w -buildid= -checklinkname=0 -X github.com/sagernet/sing-box/constant.Version=$SING_BOX_VERSION"
case "$mode" in
  linux|mac)
    if [[ $mode == linux ]]; then
      CGO_ENABLED=0 GOOS=linux go build -mod=readonly -trimpath -tags "$tags" -ldflags="$ldflags" -o "$cache/pingrunner-core" pingrunner/cmd/core
    else
      for arch in arm64 amd64; do
        CGO_ENABLED=0 GOOS=darwin GOARCH=$arch go build -mod=readonly -trimpath -tags "$tags" -ldflags="$ldflags" -o "$cache/mac-app/core-$arch" pingrunner/cmd/core
      done
    fi
    exit ;;
  check)
    go test -mod=readonly -trimpath -tags "$tags,meshcheck,$PEER_TAGS" -ldflags="-checklinkname=0" -race -c -o "$work/engine.test" pingrunner/engine
    go test -mod=readonly -trimpath -tags "$tags,integration" -ldflags="-checklinkname=0" -race -c -o "$work/flows.test" pingrunner/checks
    unshare -Urn -- sh -ec 'ip link set lo up; ip addr add 192.0.2.10/32 dev lo
      "$1/engine.test" -test.v -test.timeout=35s
      "$1/flows.test" -test.run "^TestPingrunner" -test.v -test.timeout=35s' sh "$work"
    exit ;;
  app)
    name=pingrunner
    mkdir experimental/mobile
    cp "$root/android/mobile/client.go" experimental/mobile/
    cp "$root/android/libbox/platform.go" experimental/libbox/pingrunner.go
    MOBILE_TAGS="$tags,with_low_memory,badlinkname,tfogo_checklinkname0,$PEER_TAGS" ;;
  lab)
    name=libbox
    mkdir experimental/mobile
    cp "$root/android/mobile/bind.go" experimental/mobile/ ;;
  *) echo "Expected linux, mac, check, app or lab." >&2; exit 2 ;;
esac
: "${ANDROID_HOME:?Set ANDROID_HOME}" "${JAVA_HOME:?Set JAVA_HOME}" "${ANDROID_NDK_HOME:?Set ANDROID_NDK_HOME}"
grep -Eq "^Pkg.Revision *= *${ANDROID_NDK_VERSION//./\\.}$" "$ANDROID_NDK_HOME/source.properties"
export PATH="$cache/bin:$JAVA_HOME/bin:$PATH"
mkdir -p "$cache/bin"
for tool in gomobile gobind; do
  if ! test -x "$cache/bin/$tool"; then
    GOBIN="$cache/bin" go install "github.com/sagernet/gomobile/cmd/$tool@$MOBILE_BIND_VERSION"
  fi
  go version -m "$cache/bin/$tool" | awk -v version="$MOBILE_BIND_VERSION" -v sum="$MOBILE_BIND_SUM" '$1=="mod" && $2=="github.com/sagernet/gomobile" && $3==version && $4==sum {ok=1} END {exit !ok}'
done
gomobile bind -target="$MOBILE_TARGETS" -androidapi=29 -javapkg=org.pingrunner -libname=box -trimpath \
  -ldflags="$ldflags" \
  -tags "$MOBILE_TAGS" -o "$work/libbox.aar" ./experimental/libbox ./experimental/mobile
python3 - "$work/libbox.aar" <<'PY'
import sys, zipfile
with zipfile.ZipFile(sys.argv[1]) as aar:
    libs = sorted(p for p in aar.namelist() if p.endswith('.so'))
    assert libs == ['jni/arm64-v8a/libbox.so', 'jni/x86_64/libbox.so'], 'Unexpected native payload'
    for lib in libs:
        data = aar.read(lib)
        if b'/home/' in data or b'/Users/' in data:
            raise SystemExit('Unexpected home directory in native build metadata.')
    print('One library per ABI:', *libs)
PY
install -m 600 "$work/libbox.aar" "$cache/$name.aar"
cd "$cache"
sha256sum "$name.aar" > "$name.aar.sha256"
