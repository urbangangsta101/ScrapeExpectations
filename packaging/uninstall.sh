#!/bin/sh
# Removes the app (your settings in ~/.config/ScrapeExpectations are kept).
data="${XDG_DATA_HOME:-$HOME/.local/share}"
rm -f "$HOME/.local/bin/ScrapeExpectations" "$data/applications/scrape-expectations.desktop" \
  "$data/icons/hicolor/256x256/apps/scrape-expectations.png" "$data/icons/hicolor/512x512/apps/scrape-expectations.png" "$data/icons/hicolor/scalable/apps/scrape-expectations.svg"
echo "Removed. Your settings are still in ~/.config/ScrapeExpectations (delete that folder to remove them too)."
