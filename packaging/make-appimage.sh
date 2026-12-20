#!/bin/sh
# Builds ScrapeExpectations-<version>-x86_64.AppImage from a Linux build of the app.
# Needs mksquashfs (squashfs-tools). The runtime in packaging/appimage was built from the
# AppImage project's own source (github.com/AppImage/type2-runtime), statically linked.
# usage: packaging/make-appimage.sh <app binary> <version> <output folder>
set -e
bin="$1"; ver="$2"; out="$3"
root=$(cd "$(dirname "$0")/.." && pwd)
dir=$(mktemp -d)
app="$dir/ScrapeExpectations.AppDir"
mkdir -p "$app/usr/bin" "$app/usr/share/applications" "$app/usr/share/icons/hicolor/256x256/apps" "$app/usr/share/icons/hicolor/512x512/apps" "$app/usr/share/metainfo"
install -m 755 "$bin" "$app/usr/bin/ScrapeExpectations"
install -m 755 "$root/packaging/appimage/AppRun" "$app/AppRun"
install -m 644 "$root/packaging/scrape-expectations.desktop" "$app/scrape-expectations.desktop"
echo "X-AppImage-Version=$ver" >> "$app/scrape-expectations.desktop"
install -m 644 "$root/packaging/scrape-expectations.desktop" "$app/usr/share/applications/scrape-expectations.desktop"
install -m 644 "$root/assets/icon-256.png" "$app/scrape-expectations.png"
install -m 644 "$root/assets/icon-256.png" "$app/usr/share/icons/hicolor/256x256/apps/scrape-expectations.png"
install -m 644 "$root/assets/icon-512.png" "$app/usr/share/icons/hicolor/512x512/apps/scrape-expectations.png"
cp "$app/scrape-expectations.png" "$app/.DirIcon"
sed "s/@VERSION@/$ver/" "$root/packaging/appimage/scrape-expectations.appdata.xml" > "$app/usr/share/metainfo/scrape-expectations.appdata.xml"
mksquashfs "$app" "$dir/image.sqfs" -root-owned -noappend -comp zstd -Xcompression-level 19 -b 1M -quiet >/dev/null
target="$out/ScrapeExpectations-v$ver-x86_64.AppImage"
cat "$root/packaging/appimage/runtime-x86_64" "$dir/image.sqfs" > "$target"
chmod 755 "$target"
rm -rf "$dir"
echo "$target"
