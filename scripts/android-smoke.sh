#!/usr/bin/env bash
set -euo pipefail

APK_FILE="$(ls build/android/*.apk | head -n1)"
if [ -z "$APK_FILE" ]; then
  echo "No APK found under build/android/" >&2
  exit 1
fi
echo "Installing $APK_FILE..."
adb wait-for-device
adb install -r -t "$APK_FILE"
adb logcat -c
adb shell am start -W -n dev.ploration.app/dev.mygo.MyGoActivity
sleep 5
PID="$(adb shell pidof dev.ploration.app || true)"
echo "Running PID: ${PID:-<not running>}"
OUT_DIR="${RUNNER_TEMP:-/tmp}"
adb logcat -d -v brief > "${OUT_DIR}/android-logcat.txt"
grep -E "mygo|ploration|AndroidRuntime|FATAL|SIGSEGV" "${OUT_DIR}/android-logcat.txt" | tail -n 80 || true
if [ -z "$PID" ]; then
  echo "Android app exited prematurely!" >&2
  exit 1
fi
if grep -qE "FATAL EXCEPTION|Fatal signal|panic:" "${OUT_DIR}/android-logcat.txt"; then
  echo "Fatal crash detected in Android logcat!" >&2
  exit 1
fi
echo "Android APK smoke test passed cleanly (PID=$PID)."
