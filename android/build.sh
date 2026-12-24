#!/usr/bin/env bash
#
# Builds isi-launcher.apk without Gradle: aapt2 → javac → d8 → zipalign → apksigner.
#
# Requires: JDK 17 and Android SDK build-tools 34 / platform android-34.
#   JAVA_HOME   default $HOME/.local/jdk17
#   ANDROID_HOME default $HOME/android-sdk
#
set -euo pipefail

cd "$(dirname "$0")"

JAVA_HOME="${JAVA_HOME:-$HOME/.local/jdk17}"
ANDROID_HOME="${ANDROID_HOME:-$HOME/android-sdk}"
BT="$ANDROID_HOME/build-tools/34.0.0"
AJAR="$ANDROID_HOME/platforms/android-34/android.jar"

export PATH="$JAVA_HOME/bin:$PATH"

if [ ! -f "$AJAR" ]; then
  echo "missing $AJAR — install 'platforms;android-34' with sdkmanager" >&2
  exit 1
fi

rm -rf build
mkdir -p build/classes build/dex build/gen

echo "[1/6] compiling resources"
"$BT/aapt2" compile --dir res -o build/res.zip

echo "[2/6] linking resources"
"$BT/aapt2" link \
  -o build/base.apk \
  -I "$AJAR" \
  --manifest AndroidManifest.xml \
  --java build/gen \
  --min-sdk-version 26 \
  --target-sdk-version 34 \
  --version-code 2 \
  --version-name 1.1 \
  build/res.zip

echo "[3/6] compiling java"
javac -source 8 -target 8 -Xlint:-options \
  -bootclasspath "$AJAR" \
  -d build/classes \
  $(find java build/gen -name '*.java')

echo "[4/6] dexing"
"$BT/d8" --lib "$AJAR" --min-api 26 --output build/dex \
  $(find build/classes -name '*.class')

cp build/dex/classes.dex build/classes.dex
(cd build && zip -q base.apk classes.dex)

echo "[5/6] aligning"
"$BT/zipalign" -f 4 build/base.apk build/aligned.apk

echo "[6/6] signing"
if [ ! -f keystore.jks ]; then
  keytool -genkeypair -v \
    -keystore keystore.jks \
    -alias isi \
    -keyalg RSA -keysize 2048 -validity 10000 \
    -storepass isi-launcher -keypass isi-launcher \
    -dname "CN=ISI Launcher, OU=ISI, O=ISI, L=Local, S=Local, C=US" >/dev/null 2>&1
  echo "      created local signing key keystore.jks"
fi

"$BT/apksigner" sign \
  --ks keystore.jks \
  --ks-key-alias isi \
  --ks-pass pass:isi-launcher \
  --key-pass pass:isi-launcher \
  --min-sdk-version 26 \
  --out isi-launcher.apk \
  build/aligned.apk

"$BT/apksigner" verify --print-certs isi-launcher.apk | head -6
ls -lh isi-launcher.apk
echo "done: $(pwd)/isi-launcher.apk"
