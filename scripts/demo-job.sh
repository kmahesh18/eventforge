#!/usr/bin/env bash
set -euo pipefail

API_URL="${VITE_API_BASE_URL:-http://127.0.0.1:8080}"

echo "Submitting demo image.resize job to ${API_URL}/api/v1/demo ..."
RESP="$(curl -fsS -X POST "${API_URL}/api/v1/demo")"
JOB_ID="$(echo "$RESP" | grep -oE '"id":"[^"]+"' | head -n 1 | cut -d'"' -f4)"

echo "Accepted job: ${JOB_ID}"
echo "Polling status..."

for _ in $(seq 1 30); do
  STATUS_JSON="$(curl -fsS "${API_URL}/api/v1/jobs/${JOB_ID}")"
  STATUS="$(echo "$STATUS_JSON" | sed -n 's/.*"status":"\([^"]*\)".*/\1/p')"
  echo "  status=${STATUS}"
  if [ "$STATUS" = "succeeded" ] || [ "$STATUS" = "failed" ] || [ "$STATUS" = "cancelled" ]; then
    echo ""
    echo "$STATUS_JSON"
    exit 0
  fi
  sleep 0.5
done

echo "Timed out waiting for demo job ${JOB_ID}"
exit 1
