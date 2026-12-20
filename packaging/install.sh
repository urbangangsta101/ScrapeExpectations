#!/bin/sh
# Installs Scrape Expectations for the current user (no root needed).
set -e
here=$(cd "$(dirname "$0")" && pwd)
bin="$HOME/.local/bin"
apps="${XDG_DATA_HOME:-$HOME/.local/share}/applications"
icons="${XDG_DATA_HOME:-$HOME/.local/share}/icons/hicolor"
mkdir -p "$bin" "$apps" "$icons/256x256/apps" "$icons/512x512/apps"
install -m 755 "$here/ScrapeExpectations" "$bin/ScrapeExpectations"
install -m 644 "$here/scrape-expectations.png" "$icons/256x256/apps/scrape-expectations.png"
install -m 644 "$here/scrape-expectations-512.png" "$icons/512x512/apps/scrape-expectations.png"
rm -f "$icons/scalable/apps/scrape-expectations.svg" # the old icon
sed "s|^Exec=.*|Exec=$bin/ScrapeExpectations|" "$here/scrape-expectations.desktop" > "$apps/scrape-expectations.desktop"
chmod 644 "$apps/scrape-expectations.desktop"
command -v update-desktop-database >/dev/null 2>&1 && update-desktop-database "$apps" >/dev/null 2>&1 || true
command -v gtk-update-icon-cache >/dev/null 2>&1 && gtk-update-icon-cache -q "$icons" >/dev/null 2>&1 || true
echo "Installed. Scrape Expectations is in your applications menu (or run: $bin/ScrapeExpectations)."
if ! ldconfig -p 2>/dev/null | grep -q libwebkit2gtk-4.1; then
  echo "Note: WebKitGTK 4.1 wasn't found. Install it once, e.g. sudo apt install libwebkit2gtk-4.1-0"
fi
