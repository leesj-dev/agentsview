#!/bin/sh
echo run >> "$LIMITS_TEST_DIR/limits_runs"; sleep 0.3; cat "$(dirname "$0")/envelope_openusage.json"
