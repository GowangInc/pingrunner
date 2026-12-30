#!/bin/bash
# Run on macOS from the directory prepared by make mac-inputs or demo-mac-inputs.
set -euo pipefail
app='Pingrunner.app'
zip=Pingrunner-macOS-v3.zip
if [[ ${1:-app} == demo ]]; then
    app='Pingrunner Demo.app'
    zip=Pingrunner-macOS-v1.zip
fi
out="$app/Contents"
mkdir -p "$out/MacOS" "$out/Resources" Runner.iconset
cp Info.plist "$out/Info.plist"
cp Pingrunner.html THIRD_PARTY_NOTICES.md "$out/Resources/"
for n in 16 32 128 256 512; do
    for scale in 1 2; do
        suffix=''; if [ "$scale" = 2 ]; then suffix='@2x'; fi
        dim=$((n * scale))
        sips -z "$dim" "$dim" icon.png --out "Runner.iconset/icon_${n}x${n}${suffix}.png" >/dev/null
    done
done
iconutil -c icns Runner.iconset -o "$out/Resources/Runner.icns"
for arch in arm64 x86_64; do
    xcrun swiftc -O -target "$arch-apple-macos13.0" -framework AppKit -framework WebKit -framework Security App.swift -o "Host-$arch"
done
lipo -create Host-arm64 Host-x86_64 -output "$out/MacOS/Pingrunner"
if [[ $app == Pingrunner.app ]]; then
    cp LICENSE "$out/Resources/"
    lipo -create core-arm64 core-amd64 -output "$out/MacOS/pingrunner-core"
    chmod 755 "$out/MacOS/pingrunner-core"
    codesign --force --sign - "$out/MacOS/pingrunner-core"
    lipo -archs "$out/MacOS/pingrunner-core"
fi
lipo -archs "$out/MacOS/Pingrunner"
plutil -lint "$out/Info.plist"
codesign --force --sign - "$app"
codesign --verify --deep --strict --verbose "$app"
COPYFILE_DISABLE=1 /usr/bin/zip -q -X -r "$zip" "$app"
