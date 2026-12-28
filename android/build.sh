#!/bin/bash
# Builds and signs ../Pawnel.apk without Android Studio. Works on Linux, macOS and Git Bash.
# Needs JDK 17 or later, Python 3, and the Android SDK (platform 34 and build-tools).
# Set these first. The key and its password stay outside this project:
#   ANDROID_JAR     path to platforms/android-34/android.jar
#   BUILD_TOOLS     path to a build-tools/<version> folder
#   KEYSTORE        path to your own signing key
#   KEYSTORE_PASS   its password
# To make a key:  keytool -genkeypair -keystore my.p12 -alias pawnel -keyalg RSA -keysize 3072 -validity 12000
set -euo pipefail
cd "$(dirname "$0")"
stop() { echo "Stopped: $1" >&2; exit 1; }
for v in ANDROID_JAR BUILD_TOOLS KEYSTORE KEYSTORE_PASS; do [ -n "${!v:-}" ] || stop "$v is not set. See the top of build.sh."; done
[ -f "$ANDROID_JAR" ] || stop "ANDROID_JAR does not exist."
[ -f "$KEYSTORE" ] || stop "KEYSTORE does not exist. A new key is never made by itself, because it could not update an installed app."
export KEYSTORE_PASS
"${PYTHON:-python3}" make.py
rm -rf out; mkdir -p out/gen out/cls
"$BUILD_TOOLS/aapt" package -f -m -J out/gen -M AndroidManifest.xml -S res -A assets -I "$ANDROID_JAR" -F out/a.apk
javac -Xlint:-options -nowarn -source 8 -target 8 -encoding UTF-8 -bootclasspath "$ANDROID_JAR" -d out/cls $(find src out/gen -name '*.java')
java -cp "$BUILD_TOOLS/lib/d8.jar" com.android.tools.r8.D8 --release --min-api 26 --lib "$ANDROID_JAR" --output out $(find out/cls -name '*.class')
(cd out && "$BUILD_TOOLS/aapt" add a.apk classes.dex >/dev/null)
"$BUILD_TOOLS/zipalign" -f 4 out/a.apk out/b.apk
java -jar "$BUILD_TOOLS/lib/apksigner.jar" sign --ks "$KEYSTORE" --ks-pass env:KEYSTORE_PASS --out ../Pawnel.apk out/b.apk
rm -f ../Pawnel.apk.idsig
java -jar "$BUILD_TOOLS/lib/apksigner.jar" verify --print-certs ../Pawnel.apk
