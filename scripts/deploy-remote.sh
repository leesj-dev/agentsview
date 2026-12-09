#!/bin/sh
# Install the freshly built ./agentsview on an always-on macOS host over SSH
# and run it as a launchd agent that starts at login and restarts on exit.
#
# Usage: DEPLOY_HOST=<ssh alias> [DEPLOY_PORT=8080] scripts/deploy-remote.sh
#
# The remote needs no Go toolchain: both ends must be Apple Silicon macOS,
# so the local build runs there as is. The first run writes the launchd
# plist; later runs swap the binary and restart the agent. The script waits
# until the remote daemon reports the commit that was just built.
set -eu

host=${DEPLOY_HOST:?set DEPLOY_HOST to the SSH alias of the target host}
port=${DEPLOY_PORT:-8080}
label=io.agentsview.daemon
binary=./agentsview

[ -x "$binary" ] || { echo "error: build $binary first (make build)" >&2; exit 1; }
commit=$("$binary" --version | sed -n 's/.*(commit \([0-9a-f]*\).*/\1/p')

echo "Copying $binary ($commit) to $host"
ssh "$host" 'mkdir -p "$HOME/.local/bin" "$HOME/.agentsview"'
scp -q "$binary" "$host:.local/bin/agentsview.new"

# Renaming over the old binary leaves a running daemon on its open inode,
# so the swap is atomic and the restart below picks up the new file.
ssh "$host" LABEL="$label" PORT="$port" sh -s <<'REMOTE'
set -eu
bin="$HOME/.local/bin/agentsview"
mv "$bin.new" "$bin"
plist="$HOME/Library/LaunchAgents/$LABEL.plist"
launchd_domain="gui/$(id -u)"
if [ ! -f "$plist" ]; then
  mkdir -p "$HOME/Library/LaunchAgents"
  cat > "$plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>$LABEL</string>
  <key>ProgramArguments</key>
  <array>
    <string>$bin</string>
    <string>serve</string>
    <string>--port</string><string>$PORT</string>
    <string>--no-browser</string>
  </array>
  <key>EnvironmentVariables</key>
  <dict>
    <key>PATH</key><string>$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin</string>
  </dict>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>ThrottleInterval</key><integer>10</integer>
  <key>StandardOutPath</key><string>$HOME/.agentsview/launchd.log</string>
  <key>StandardErrorPath</key><string>$HOME/.agentsview/launchd.log</string>
</dict>
</plist>
PLIST
  launchctl bootstrap "$launchd_domain" "$plist"
  echo "Installed launchd agent $LABEL"
else
  launchctl kickstart -k "$launchd_domain/$LABEL"
fi
# The optional MCP HTTP gateway runs the same binary; restart it so it does
# not keep serving the previous build.
mcp_label=io.agentsview.mcp-http
if launchctl print "$launchd_domain/$mcp_label" >/dev/null 2>&1; then
  launchctl kickstart -k "$launchd_domain/$mcp_label"
  echo "Restarted launchd agent $mcp_label"
fi
REMOTE

echo "Waiting for $host to serve $commit"
i=0
while [ $i -lt 90 ]; do
  if ssh "$host" '"$HOME/.local/bin/agentsview" daemon status 2>/dev/null' | grep -q "$commit"; then
    echo "Deployed $commit to $host"
    exit 0
  fi
  i=$((i + 1))
  sleep 2
done
echo "error: $host did not report $commit; see ~/.agentsview/launchd.log there" >&2
exit 1
