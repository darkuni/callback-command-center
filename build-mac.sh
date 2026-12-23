#!/bin/sh
# Builds a universal (Apple silicon + Intel) app in a disk image. Needs a Mac.
set -e
VERSION="${1:-dev}"
export CGO_ENABLED=1 GOOS=darwin GOFLAGS=-mod=vendor MACOSX_DEPLOYMENT_TARGET=11.0
LDFLAGS="-s -w -X main.version=${VERSION}"
APP="dist/dmg/Callback Command Center.app"
BIN="$APP/Contents/MacOS/CallbackCommandCenter"
rm -rf dist/dmg dist/*.dmg
mkdir -p "$APP/Contents/MacOS"
GOARCH=arm64 CC="clang -arch arm64" go build -trimpath -ldflags "$LDFLAGS" -o dist/mac-arm64 .
GOARCH=amd64 CC="clang -arch x86_64" go build -trimpath -ldflags "$LDFLAGS" -o dist/mac-amd64 .
lipo -create -output "$BIN" dist/mac-arm64 dist/mac-amd64
rm dist/mac-arm64 dist/mac-amd64
V=${VERSION#v}; case "$V" in [0-9]*) ;; *) V=0.0.0 ;; esac
cat > "$APP/Contents/Info.plist" <<P
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleName</key><string>Callback Command Center</string>
<key>CFBundleIdentifier</key><string>com.monroeworld.callback-command-center</string>
<key>CFBundleExecutable</key><string>CallbackCommandCenter</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>$V</string>
<key>CFBundleVersion</key><string>$V</string>
<key>LSMinimumSystemVersion</key><string>11.0</string>
<key>NSHighResolutionCapable</key><true/>
<key>NSLocalNetworkUsageDescription</key><string>Connects to your Callback phone over USB or Wi-Fi.</string>
</dict></plist>
P
codesign --force --sign - "$APP"
codesign --verify --strict "$APP"
ln -s /Applications dist/dmg/Applications
hdiutil create -quiet -volname "Callback Command Center" -srcfolder dist/dmg -format UDZO dist/CallbackCommandCenter-mac-universal.dmg
rm -rf dist/dmg
