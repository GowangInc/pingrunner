#!/bin/bash
# One gomobile bind invocation: one Go runtime per ABI. The module cache stays read-only.
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
source tools/upstreams.lock
root=$PWD
cache=$(realpath "${1:?Build cache required}")
: "${ANDROID_HOME:?Set ANDROID_HOME}" "${JAVA_HOME:?Set JAVA_HOME}" "${ANDROID_NDK_HOME:?Set ANDROID_NDK_HOME}"
grep -Eq "^Pkg.Revision *= *${ANDROID_NDK_VERSION//./\\.}$" "$ANDROID_NDK_HOME/source.properties"
export GOTOOLCHAIN=$MOBILE_GO GOFLAGS=-buildvcs=false GOWORK=off
export PATH="$cache/bin:$JAVA_HOME/bin:$(go env GOROOT)/bin:$PATH"
mkdir -p "$cache/bin"
for tool in gomobile gobind; do
  if ! test -x "$cache/bin/$tool"; then
    GOBIN="$cache/bin" go install "github.com/sagernet/gomobile/cmd/$tool@$MOBILE_BIND_VERSION"
  fi
  go version -m "$cache/bin/$tool" | awk -v version="$MOBILE_BIND_VERSION" -v sum="$MOBILE_BIND_SUM" '$1=="mod" && $2=="github.com/sagernet/gomobile" && $3==version && $4==sum {ok=1} END {exit !ok}'
done
go mod verify
parser=$(go list -m -f '{{.Path}}@{{.Version}}' gopkg.in/yaml.v3)
module=$(go mod download -json "github.com/sagernet/sing-box@v$SING_BOX_VERSION" | python3 -c 'import json,sys; m=json.load(sys.stdin); assert m["Sum"]==sys.argv[1]; print(m["Dir"])' "$SING_BOX_MODULE_SUM")
work=$(mktemp -d "$cache/mobile.XXXXXXXX")
cp -a "$module/." "$work/"
chmod u+w "$work" "$work/experimental" "$work/go.mod" "$work/go.sum"
mkdir "$work/experimental/mobile"
cp android/mobile/bind.go "$work/experimental/mobile/"
cd "$work"
# The pruned module graph needs the policy parser before binding.
go mod edit -require="$parser"
go mod verify
# Go records local replacements in build metadata even with -trimpath.
ln -s "$root" pingrunner
go mod edit -require=pingrunner@v0.0.0 -replace=pingrunner=./pingrunner
gomobile bind -target="$MOBILE_TARGETS" -androidapi=29 -javapkg=org.pingrunner -libname=box -trimpath \
  -ldflags="-s -w -buildid= -checklinkname=0 -X github.com/sagernet/sing-box/constant.Version=$SING_BOX_VERSION" \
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
install -m 600 "$work/libbox.aar" "$cache/libbox.aar"
cd "$cache"
sha256sum libbox.aar > libbox.aar.sha256
