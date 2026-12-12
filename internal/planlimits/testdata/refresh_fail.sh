#!/bin/sh
echo refresh >> "$LIMITS_TEST_DIR/refresh_runs"; echo "login expired" >&2; exit 3
