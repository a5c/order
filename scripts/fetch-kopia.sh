#!/bin/sh
# Download pinned Kopia 0.23.1 and place the binary at the destination path.
set -eu
os="${1:?linux or windows}"
dest="${2:?destination path}"
version=0.23.1
case "$os" in
  linux)
    name="kopia-${version}-linux-x64.tar.gz"
    sha=416d0f84a3dbb321a8b2d8f0997b1a0a6e915babe79ee76fa6e4d2bd1e1c5178
    ;;
  windows)
    name="kopia-${version}-windows-x64.zip"
    sha=f0369d9657dbe47a1b8b6ff4e308c5958a4813b405d4e32ae9d81b3f2b3d8251
    ;;
  *)
    echo "unknown os $os" >&2
    exit 1
    ;;
esac
workdir=$(mktemp -d)
trap 'rm -rf "$workdir"' EXIT
url="https://github.com/kopia/kopia/releases/download/v${version}/${name}"
curl -fsSL -o "$workdir/$name" "$url"
echo "$sha  $workdir/$name" | sha256sum -c -
mkdir -p "$(dirname "$dest")"
if [ "$os" = linux ]; then
  tar -xzf "$workdir/$name" -C "$workdir"
  install -m 0755 "$workdir/kopia-${version}-linux-x64/kopia" "$dest"
else
  unzip -q "$workdir/$name" -d "$workdir/win"
  bin=$(find "$workdir/win" -type f -name kopia.exe | head -n 1)
  test -n "$bin"
  cp "$bin" "$dest"
  if [ -f "$workdir/win/kopia-${version}-windows-x64/LICENSE" ]; then
    cp "$workdir/win/kopia-${version}-windows-x64/LICENSE" "$(dirname "$dest")/KOPIA-LICENSE.txt" 2>/dev/null || true
  fi
  find "$workdir/win" -type f -name LICENSE -exec cp {} "$(dirname "$dest")/KOPIA-LICENSE.txt" \;
fi
echo "kopia ${version} -> $dest"
