#!/usr/bin/env bash
# Builds the signed APK. Needs: JDK 17, the Android SDK (ANDROID_HOME), the address of the
# institution and your own signing key. README.md has an example.
# Never keep the key or its password in the repository.
set -euo pipefail
cd "$(dirname "$0")/.."
: "${ANDROID_HOME:?Set ANDROID_HOME to the Android SDK}"
: "${EXPO_PUBLIC_SERVER:?Set EXPO_PUBLIC_SERVER to the address of the program for clients}"
[[ "$EXPO_PUBLIC_SERVER" == https://* ]] || { echo "EXPO_PUBLIC_SERVER must begin with https://" >&2; exit 1; }
: "${BINAS_KEYSTORE:?Set BINAS_KEYSTORE to the signing key file}"
: "${BINAS_KEYSTORE_PASSWORD_FILE:?Set BINAS_KEYSTORE_PASSWORD_FILE to the file with its password}"
ARCHS="${ARCHS:-arm64-v8a,armeabi-v7a}"
OUT="${OUT:-$PWD/dist/binas-core-client.apk}"
TOOLS="$(ls -d "$ANDROID_HOME"/build-tools/* | sort -V | tail -1)"

export NODE_ENV=production EXPO_PUBLIC_SERVER
npx expo prebuild --platform android --no-install
(cd android && ./gradlew assembleRelease --no-daemon -PreactNativeArchitectures="$ARCHS" -Dorg.gradle.jvmargs="-Xmx5g -XX:MaxMetaspaceSize=1g")

mkdir -p "$(dirname "$OUT")"
"$TOOLS/zipalign" -P 16 -f 4 android/app/build/outputs/apk/release/app-release.apk "$OUT"
"$TOOLS/apksigner" sign --ks "$BINAS_KEYSTORE" --ks-pass "file:$BINAS_KEYSTORE_PASSWORD_FILE" "$OUT"
"$TOOLS/apksigner" verify --print-certs "$OUT"
echo "Ready: $OUT"
