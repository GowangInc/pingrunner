#!/bin/bash
# No Gradle, user project settings or automatic SDK installation.
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
source tools/upstreams.lock
sdk=${ANDROID_HOME:?Set ANDROID_HOME to the Android SDK}
export PATH="${JAVA_HOME:?Set JAVA_HOME to JDK 21}/bin:$sdk/build-tools/$BUILD_TOOLS:$PATH"
platform="$sdk/platforms/android-$ANDROID_API/android.jar"
variant=${1:?Expected app, demo or lab}
out=$(realpath "${2:?Output directory required}")
cache=${CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/pingrunner-build}
mkdir -p "$cache"
build=$(mktemp -d "$cache/$variant.XXXXXXXX")
mkdir -p "$build"/{assets,classes,dex}
cp THIRD_PARTY_NOTICES.md "$build/assets/"
extra=()
case "$variant" in
  demo)
    cp "$out/Pingrunner-v1.html" "$build/assets/Pingrunner.html"
    ;;
  lab|app)
    if [[ $variant == app ]]; then
      cp LICENSE "$cache/Pingrunner.html" "$build/assets/"
      aar="$cache/pingrunner.aar"
    else
      aar=${PINGRUNNER_AAR:-$cache/libbox.aar}
    fi
    (cd "$(dirname "$aar")"; sha256sum -c "$(basename "$aar").sha256")
    unzip -q "$aar" 'classes.jar' 'jni/*/*.so' -d "$build"
    mv "$build/jni" "$build/lib"
    extra=("$build/classes.jar")
    ;;
  *) echo 'Choose app, demo or lab.' >&2; exit 2 ;;
esac
src=android/$variant
apk="$out/Pingrunner-Android-$variant-v1.apk"
if [[ $variant == app ]]; then apk="$out/Pingrunner-Android-v3.apk"; fi
aapt2 compile --dir android/demo/res -o "$build/res.zip"
aapt2 link -o "$build/app.apk" -I "$platform" --manifest "$src/AndroidManifest.xml" -A "$build/assets" "$build/res.zip"
javac -encoding UTF-8 --release 11 -classpath "$platform:$build/classes.jar" -d "$build/classes" "$src"/*.java
d8 --min-api 29 --lib "$platform" --output "$build/dex" "${extra[@]}" "$build"/classes/org/pingrunner/"$variant"/*.class
(cd "$build/dex"; zip -Xq ../app.apk classes*.dex)
if [ "$variant" != demo ]; then (cd "$build"; zip -Xq0 app.apk lib/*/*.so); fi
zipalign -P 16 -f 4 "$build/app.apk" "$build/aligned.apk"
# Release signing is explicit and restricted to the native app. Never fall
# back to a disposable key when the release signer is unavailable.
store=${PINGRUNNER_TEST_STORE:-$build/demo.p12}
pass=PINGRUNNER_TEST_PASS
if [[ -n ${PINGRUNNER_RELEASE_STORE:-} ]]; then
  [[ $variant == app && -f $PINGRUNNER_RELEASE_STORE && -n ${PINGRUNNER_RELEASE_PASS:-} ]]
  store=$PINGRUNNER_RELEASE_STORE
  pass=PINGRUNNER_RELEASE_PASS
elif [[ -z ${PINGRUNNER_TEST_STORE:-} ]]; then
  PINGRUNNER_TEST_PASS=$(openssl rand -hex 24)
  export PINGRUNNER_TEST_PASS
  keytool -genkeypair -keyalg RSA -keysize 3072 -validity 3650 -alias preview -dname 'CN=Pingrunner Local Test' -keystore "$store" -storepass:env PINGRUNNER_TEST_PASS -noprompt
fi
apksigner sign --ks "$store" --ks-pass "env:$pass" --v4-signing-enabled false --out "$build/signed.apk" "$build/aligned.apk"
apksigner verify --verbose "$build/signed.apk"
zipalign -c -P 16 4 "$build/signed.apk"
if [ "$variant" = demo ]; then
  permissions=$(aapt dump permissions "$build/signed.apk")
  if [[ "$permissions" == *uses-permission* ]]; then
    echo 'The offline preview must have no permissions.' >&2; exit 1
  fi
fi
install -m 600 "$build/signed.apk" "$apk"
printf '%s\n' "$apk"
