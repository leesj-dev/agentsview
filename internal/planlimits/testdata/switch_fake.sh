#!/bin/sh
# A fake `crossbar switch`. The signed-in account is kept in the file
# $FAKE_SWITCH_STATE; codex@9f9f9f9f is always refused.
state="$FAKE_SWITCH_STATE"
active=$(cat "$state" 2>/dev/null || echo "codex@1a2b3c4d")
if [ -n "$1" ]; then
  if [ "$1" = "codex@9f9f9f9f" ]; then
    echo "crossbar: Close the Codex session running in a terminal first." >&2
    refused=1
  else
    active="$1"
    echo "$active" >"$state"
  fi
fi
entry() {
  if [ "$active" = "$1" ]; then
    printf '"%s":{"app":"codex","active":true,"switchable":false}' "$1"
  else
    printf '"%s":{"app":"codex","active":false,"switchable":true}' "$1"
  fi
}
printf '{"schema":"crossbar.switch.v1","accounts":{%s,%s,%s}}\n' \
  "$(entry codex@1a2b3c4d)" "$(entry codex@5e6f7a8b)" "$(entry codex@9f9f9f9f)"
[ -n "$refused" ] && exit 7
exit 0
