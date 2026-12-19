#!/bin/bash
# Double-click to start Sonar DMX Controller on an Apple Silicon (M1/M2/M3/M4) Mac.
cd "$(dirname "$0")" || exit 1
xattr -d com.apple.quarantine ./sonar-dmx-mac-arm64 2>/dev/null
chmod +x ./sonar-dmx-mac-arm64
echo "Starting Sonar DMX Controller (phones and iPads can join: Show tab, Use your phone). Close this window (or press Ctrl+C) to stop it."
# caffeinate keeps the Mac awake while the app runs, so a schedule keeps playing.
# -remote lets a phone or iPad on the same Wi-Fi join with the PIN or QR code.
# An older copy still running keeps port 8080, so you'd keep seeing the old
# version after an update. Stop it first.
pkill -f 'sonar-dmx-mac-' 2>/dev/null && sleep 1
exec caffeinate -i ./sonar-dmx-mac-arm64 -remote "$@"
