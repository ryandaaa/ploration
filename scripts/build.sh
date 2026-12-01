#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

PLATFORMS="${PLATFORMS:-linux/amd64}"
RUN_TESTS="${RUN_TESTS:-0}"
PDFIUM_BUILD="${PDFIUM_BUILD:-8179}"

fetch_pdfium_linux() {
  local goarch="$1"
  local parch=""
  case "$goarch" in
    amd64) parch="x64" ;;
    arm64) parch="arm64" ;;
    *) return 0 ;;
  esac

  local dest_dir="resources/linux-${goarch}"
  local dest="${dest_dir}/libpdfium.so"
  mkdir -p "$dest_dir"
  if [ -f "$dest" ]; then
    return 0
  fi

  local host_arch
  host_arch="$(uname -m)"
  if [ "$goarch" = "amd64" ] && [ "$host_arch" = "x86_64" ] && [ -f "$HOME/.local/lib/libpdfium.so" ]; then
    cp "$HOME/.local/lib/libpdfium.so" "$dest"
    return 0
  fi
  if [ "$goarch" = "arm64" ] && { [ "$host_arch" = "aarch64" ] || [ "$host_arch" = "arm64" ]; } && [ -f "$HOME/.local/lib/libpdfium.so" ]; then
    cp "$HOME/.local/lib/libpdfium.so" "$dest"
    return 0
  fi

  echo "Downloading libpdfium.so for linux/${goarch} (chromium/${PDFIUM_BUILD})..."
  local tmpdir
  tmpdir="$(mktemp -d)"
  curl -fsSL "https://github.com/bblanchon/pdfium-binaries/releases/download/chromium%2F${PDFIUM_BUILD}/pdfium-linux-${parch}.tgz" \
    | tar -C "$tmpdir" -xzf - lib/libpdfium.so
  mv "$tmpdir/lib/libpdfium.so" "$dest"
  rm -rf "$tmpdir"
}

IFS=',' read -ra TARGETS <<< "$PLATFORMS"
for tgt in "${TARGETS[@]}"; do
  case "$tgt" in
    linux/amd64) fetch_pdfium_linux amd64 ;;
    linux/arm64) fetch_pdfium_linux arm64 ;;
  esac
done

if [ "${RUN_TESTS}" = "1" ]; then
  echo "Running go vet and race tests..."
  go vet ./...
  if [ -z "${DISPLAY:-}" ] && command -v xvfb-run >/dev/null 2>&1; then
    xvfb-run -a go test -race -count=1 -timeout 180s ./...
  else
    go test -race -count=1 -timeout 180s ./...
  fi
fi

if [ -n "${PKG_VERSION:-}" ]; then
  MYGO_JSON_BAK="$(mktemp)"
  cp mygo.json "$MYGO_JSON_BAK"
  trap 'cp "$MYGO_JSON_BAK" mygo.json && rm -f "$MYGO_JSON_BAK"' EXIT
  python3 -c 'import json, sys; p="mygo.json"; d=json.load(open(p)); d["version"]=sys.argv[1]; json.dump(d, open(p,"w"), indent=2); open(p,"a").write("\n")' "$PKG_VERSION"
  echo "Building Ploration version ${PKG_VERSION} for platforms: ${PLATFORMS}"
else
  echo "Building Ploration for platforms: ${PLATFORMS}"
fi
go tool mygo build -platform "$PLATFORMS" "$@"

verify_deb() {
  local deb="$1"
  echo "Verifying Debian package: ${deb}"
  local info contents
  info="$(dpkg-deb -I "$deb")"
  contents="$(dpkg-deb -c "$deb")"
  echo "$info"
  if echo "$info" | grep -qi "webkit"; then
    echo "ERROR: .deb unexpectedly depends on WebKitGTK" >&2
    exit 1
  fi
  for req in "./usr/bin/ploration" "./opt/ploration/ploration" "./opt/ploration/libpdfium.so" "./opt/ploration/libSqlitecore.so" "./usr/share/applications/ploration.desktop"; do
    if ! echo "$contents" | grep -qF "$req"; then
      echo "ERROR: expected file missing in .deb: ${req}" >&2
      exit 1
    fi
  done
}

shopt -s nullglob
debs=(build/linux-*/*.deb)
if [ "${#debs[@]}" -gt 0 ]; then
  for deb in "${debs[@]}"; do
    verify_deb "$deb"
  done
  (
    cd build
    find . -maxdepth 2 -type f \( -name '*.deb' -o -name '*.rpm' -o -name '*.tar.gz' -o -name '*.exe' \) -print0 \
      | sort -z | xargs -0 sha256sum > SHA256SUMS.txt
  )
fi
shopt -u nullglob

echo "Build complete."
