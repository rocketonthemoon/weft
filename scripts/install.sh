#!/bin/sh
# POSIX installer for weft on Linux.
# Downloads and verifies the release artifact against SHA256SUMS (published by .github/workflows/release.yml).
# If an AppImage is published for the release, installs it to ~/.local/bin/weft and writes
# ~/.local/share/applications/weft.desktop. Current releases publish .deb packages only; in that case
# this script prints the verified .deb install instructions (or downloads + verifies it with --deb).
set -eu

REPO="${WEFT_REPO:-rocketonthemoon/weft}"
VERSION="${WEFT_VERSION:-}"
INSTALL_DIR="${WEFT_INSTALL_DIR:-$HOME/.local/bin}"
DESKTOP_DIR="${XDG_DATA_HOME:-$HOME/.local/share}/applications"
DOWNLOAD_DEB=0

usage() {
  cat <<'EOF'
Usage: scripts/install.sh [--version <ver>] [--deb] [--help]

Environment variables:
  WEFT_REPO         GitHub repository (default: rocketonthemoon/weft)
  WEFT_VERSION      Release version or tag, e.g. 0.6.1 or v0.6.1 (default: latest)
  WEFT_INSTALL_DIR  Destination directory for AppImage (default: ~/.local/bin)
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --version)
      [ "$#" -ge 2 ] || { echo "Missing value for --version" >&2; exit 2; }
      VERSION="$2"
      shift 2
      ;;
    --deb)
      DOWNLOAD_DEB=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

fetch() {
  url="$1"
  out="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL --proto '=https' --tlsv1.2 -o "$out" "$url"
  elif command -v wget >/dev/null 2>&1; then
    wget -q --https-only -O "$out" "$url"
  else
    echo "Error: curl or wget is required." >&2
    exit 1
  fi
}

fetch_text() {
  url="$1"
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL --proto '=https' --tlsv1.2 "$url"
  elif command -v wget >/dev/null 2>&1; then
    wget -qO- --https-only "$url"
  else
    echo "Error: curl or wget is required." >&2
    exit 1
  fi
}

sha256_of() {
  file="$1"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$file" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$file" | awk '{print $1}'
  else
    echo "Error: sha256sum or shasum is required to verify the download." >&2
    exit 1
  fi
}

verify_sha256() {
  file="$1"
  artifact="$2"
  sums_file="$3"
  expected="$(awk -v name="$artifact" '{
    f = $2
    sub(/^\*/, "", f)
    sub(/^\.\//, "", f)
    if (f == name) { print tolower($1); exit }
  }' "$sums_file")"
  if [ -z "$expected" ]; then
    echo "Error: $artifact not found in SHA256SUMS." >&2
    exit 1
  fi
  actual="$(sha256_of "$file" | tr '[:upper:]' '[:lower:]')"
  if [ "$actual" != "$expected" ]; then
    echo "Error: SHA-256 checksum mismatch for $artifact." >&2
    echo "  expected: $expected" >&2
    echo "  actual:   $actual" >&2
    exit 1
  fi
  echo "Verified SHA-256 checksum for $artifact."
}

arch_raw="$(uname -m)"
case "$arch_raw" in
  x86_64|amd64)
    deb_arch="amd64"
    appimage_arch="x86_64"
    ;;
  aarch64|arm64)
    deb_arch="arm64"
    appimage_arch="arm64"
    ;;
  *)
    echo "Error: unsupported architecture: $arch_raw" >&2
    exit 1
    ;;
esac

if [ -z "$VERSION" ]; then
  tag="$(fetch_text "https://api.github.com/repos/$REPO/releases/latest" | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
  if [ -z "$tag" ]; then
    echo "Error: could not determine latest release version for $REPO." >&2
    exit 1
  fi
else
  case "$VERSION" in
    v*) tag="$VERSION" ;;
    *) tag="v$VERSION" ;;
  esac
fi

ver="${tag#v}"
base_url="https://github.com/$REPO/releases/download/$tag"

tmpdir="$(mktemp -d "${TMPDIR:-/tmp}/weft-install.XXXXXX")"
trap 'rm -rf "$tmpdir"' EXIT INT TERM

sums_file="$tmpdir/SHA256SUMS"
echo "Downloading SHA256SUMS for $tag..."
fetch "$base_url/SHA256SUMS" "$sums_file"

appimage_name="weft_${ver}_linux_${appimage_arch}.AppImage"
deb_name="weft_${ver}_linux_${deb_arch}.deb"

has_entry() {
  awk -v name="$1" '{
    f = $2
    sub(/^\*/, "", f)
    sub(/^\.\//, "", f)
    if (f == name) { found = 1; exit }
  } END { exit found ? 0 : 1 }' "$sums_file"
}

if [ "$DOWNLOAD_DEB" -eq 0 ] && has_entry "$appimage_name"; then
  artifact_path="$tmpdir/$appimage_name"
  echo "Downloading $appimage_name..."
  fetch "$base_url/$appimage_name" "$artifact_path"
  verify_sha256 "$artifact_path" "$appimage_name" "$sums_file"

  mkdir -p "$INSTALL_DIR" "$DESKTOP_DIR"
  dest="$INSTALL_DIR/weft"
  install -m 0755 "$artifact_path" "$dest"

  desktop_file="$DESKTOP_DIR/weft.desktop"
  cat >"$desktop_file" <<EOF
[Desktop Entry]
Type=Application
Name=weft
Comment=The agent design harness
Exec=$dest %F
Terminal=false
Categories=Development;
StartupWMClass=weft
EOF

  echo "Installed weft to $dest"
  echo "Wrote desktop entry to $desktop_file"
  case ":${PATH:-}:" in
    *":$INSTALL_DIR:"*) ;;
    *)
      echo ""
      echo "Note: $INSTALL_DIR is not on your PATH yet. Add this to your shell profile:"
      echo "  export PATH=\"$INSTALL_DIR:\$PATH\""
      ;;
  esac
  exit 0
fi

if has_entry "$deb_name"; then
  if [ "$DOWNLOAD_DEB" -eq 1 ]; then
    deb_path="./$deb_name"
    tmp_deb="$tmpdir/$deb_name"
    echo "Downloading $deb_name..."
    fetch "$base_url/$deb_name" "$tmp_deb"
    verify_sha256 "$tmp_deb" "$deb_name" "$sums_file"
    mv "$tmp_deb" "$deb_path"
    echo "Saved verified package to $deb_path"
    echo "Install it with:"
    echo "  sudo apt install $deb_path"
    exit 0
  fi
  echo "Release $tag publishes $deb_name (verified in SHA256SUMS), not an AppImage." >&2
  echo "Run with --deb to download and verify it, or install directly:" >&2
  echo "  curl -fsSLO $base_url/$deb_name" >&2
  echo "  curl -fsSLO $base_url/SHA256SUMS" >&2
  echo "  grep \" $deb_name\$\" SHA256SUMS | sha256sum -c -" >&2
  echo "  sudo apt install ./$deb_name" >&2
  exit 1
fi

echo "Error: release $tag does not list $appimage_name or $deb_name in SHA256SUMS." >&2
exit 1
