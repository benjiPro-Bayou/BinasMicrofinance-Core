#!/usr/bin/env bash
# Builds the signed preview APK. Needs: JDK 17, the Android SDK (ANDROID_HOME) and your own signing key.
#   BINAS_KEYSTORE=/safe/place/preview.p12 BINAS_KEYSTORE_PASSWORD_FILE=/safe/place/password.txt npm run apk
# Never keep the key or its password in the repository.
set -euo pipefail
cd "$(dirname "$0")/.."
: "${ANDROID_HOME:?Set ANDROID_HOME to the Android SDK}"
: "${BINAS_KEYSTORE:?Set BINAS_KEYSTORE to the signing key file}"
: "${BINAS_KEYSTORE_PASSWORD_FILE:?Set BINAS_KEYSTORE_PASSWORD_FILE to the file with its password}"
ARCHS="${ARCHS:-arm64-v8a,armeabi-v7a}"
OUT="${OUT:-$PWD/dist/binas-core-client-preview.apk}"
TOOLS="$(ls -d "$ANDROID_HOME"/build-tools/* | sort -V | tail -1)"

export NODE_ENV=production
npx expo prebuild --platform android --no-install
(cd android && ./gradlew assembleRelease --no-daemon -PreactNativeArchitectures="$ARCHS" -Dorg.gradle.jvmargs="-Xmx5g -XX:MaxMetaspaceSize=1g")

mkdir -p "$(dirname "$OUT")"
"$TOOLS/zipalign" -P 16 -f 4 android/app/build/outputs/apk/release/app-release.apk "$OUT"
"$TOOLS/apksigner" sign --ks "$BINAS_KEYSTORE" --ks-pass "file:$BINAS_KEYSTORE_PASSWORD_FILE" "$OUT"
"$TOOLS/apksigner" verify --print-certs "$OUT"
echo "Ready: $OUT"
