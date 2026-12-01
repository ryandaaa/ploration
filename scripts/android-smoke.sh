#!/usr/bin/env bash
set -euo pipefail

APK_FILE="$(ls build/android/*.apk | head -n1)"
if [ -z "$APK_FILE" ]; then
  echo "No APK found under build/android/" >&2
  exit 1
fi

OUT_DIR="${RUNNER_TEMP:-/tmp}"
LOG_FILE="${OUT_DIR}/android-logcat.txt"
SHOT_FILE="${OUT_DIR}/android-emulator.png"

echo "Installing $APK_FILE..."
adb wait-for-device
adb install -r -t "$APK_FILE"
adb logcat -c

echo "Launching dev.ploration.app/dev.mygo.MyGoActivity..."
adb shell input keyevent 82 || true
timeout 30s adb shell am start -W -n dev.ploration.app/dev.mygo.MyGoActivity || true
sleep 5

adb exec-out screencap -p > "$SHOT_FILE" || true
adb logcat -d -v brief > "$LOG_FILE"
adb shell dumpsys window | grep -E "mCurrentFocus|mFocusedApp" || true

echo "=== Relevant Android Logcat ==="
grep -E "mygo|ploration|AndroidRuntime|FATAL|SIGSEGV|Go" "$LOG_FILE" | tail -n 100 || true

PID="$(adb shell pidof dev.ploration.app || true)"
echo "Running PID: ${PID:-<not running>}"
if [ -z "$PID" ]; then
  echo "Android app is not running after launch!" >&2
  exit 1
fi
if grep -qE "FATAL EXCEPTION|Fatal signal|panic:" "$LOG_FILE"; then
  echo "Fatal crash detected in Android logcat!" >&2
  exit 1
fi
echo "Android APK smoke test passed cleanly (PID=$PID)."
