#!/usr/bin/env bash
set -euo pipefail

API_URL="${API_URL:-http://127.0.0.1:8080}"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

echo "=== EventForge Phase 3 Cross-Runtime Integration Verification ==="
echo "Target API: $API_URL"

# 1. Check both Go and Rust workers are online
WORKERS_JSON="$(curl -sf "$API_URL/api/v1/workers")"
GO_ONLINE="$(echo "$WORKERS_JSON" | jq '[.items[] | select(.online == true and .runtime == "go")] | length')"
RUST_ONLINE="$(echo "$WORKERS_JSON" | jq '[.items[] | select(.online == true and .runtime == "rust")] | length')"
echo "[1/7] Workers online -> Go: $GO_ONLINE, Rust: $RUST_ONLINE"
if [ "$GO_ONLINE" -lt 1 ] || [ "$RUST_ONLINE" -lt 1 ]; then
  echo "ERROR: Both Go and Rust workers must be online (run: make dev-mixed)"
  exit 1
fi

poll_job() {
  local job_id="$1"
  local status=""
  for _ in $(seq 1 60); do
    local body
    body="$(curl -sf "$API_URL/api/v1/jobs/$job_id")"
    status="$(echo "$body" | jq -r '.status')"
    if [ "$status" = "succeeded" ] || [ "$status" = "failed" ] || [ "$status" = "dead_lettered" ] || [ "$status" = "cancelled" ]; then
      echo "$body"
      return 0
    fi
    sleep 0.25
  done
  echo "ERROR: Timed out waiting for job $job_id (last status=$status)" >&2
  return 1
}

# 2. Checksum parity: Go vs Rust vs sha256sum
printf 'eventforge-phase3-cross-runtime-checksum-test-payload-2026\n' > "$TMP_DIR/sample.txt"
EXPECTED_SHA="$(sha256sum "$TMP_DIR/sample.txt" | awk '{print $1}')"
TXT_ART="$(curl -sf -X POST "$API_URL/api/v1/artifacts" -F "file=@$TMP_DIR/sample.txt" | jq -r '.id')"

GO_CHK_ID="$(curl -sf -X POST "$API_URL/api/v1/jobs" -H 'Content-Type: application/json' \
  -d "{\"type\":\"file.checksum\",\"input_artifact_id\":\"$TXT_ART\",\"requested_runtime\":\"go\",\"payload\":{}}" | jq -r '.id')"
RUST_CHK_ID="$(curl -sf -X POST "$API_URL/api/v1/jobs" -H 'Content-Type: application/json' \
  -d "{\"type\":\"file.checksum\",\"input_artifact_id\":\"$TXT_ART\",\"requested_runtime\":\"rust\",\"payload\":{}}" | jq -r '.id')"

GO_CHK="$(poll_job "$GO_CHK_ID")"
RUST_CHK="$(poll_job "$RUST_CHK_ID")"

GO_HASH="$(echo "$GO_CHK" | jq -r '.result.sha256 // .result.checksum')"
RUST_HASH="$(echo "$RUST_CHK" | jq -r '.result.checksum // .result.sha256')"
GO_RT="$(echo "$GO_CHK" | jq -r '.executed_runtime')"
RUST_RT="$(echo "$RUST_CHK" | jq -r '.executed_runtime')"

echo "[2/7] SHA-256 parity -> expected=$EXPECTED_SHA go=$GO_HASH($GO_RT) rust=$RUST_HASH($RUST_RT)"
[ "$GO_HASH" = "$EXPECTED_SHA" ] && [ "$RUST_HASH" = "$EXPECTED_SHA" ] && [ "$GO_RT" = "go" ] && [ "$RUST_RT" = "rust" ]

# 3. Rust-only file.blake3 with requested_runtime=auto
B3_ID="$(curl -sf -X POST "$API_URL/api/v1/jobs" -H 'Content-Type: application/json' \
  -d "{\"type\":\"file.blake3\",\"input_artifact_id\":\"$TXT_ART\",\"requested_runtime\":\"auto\",\"payload\":{}}" | jq -r '.id')"
B3_RES="$(poll_job "$B3_ID")"
B3_RT="$(echo "$B3_RES" | jq -r '.executed_runtime')"
B3_HASH="$(echo "$B3_RES" | jq -r '.result.checksum')"
echo "[3/7] Rust-only file.blake3 (auto routed) -> runtime=$B3_RT blake3=${B3_HASH:0:16}..."
[ "$B3_RT" = "rust" ] && [ "${#B3_HASH}" -eq 64 ]

# 4. Unsupported runtime rejection (csv.analyze on rust -> HTTP 400)
BAD_CODE="$(curl -s -o /dev/null -w '%{http_code}' -X POST "$API_URL/api/v1/jobs" -H 'Content-Type: application/json' \
  -d "{\"type\":\"csv.analyze\",\"input_artifact_id\":\"$TXT_ART\",\"requested_runtime\":\"rust\",\"payload\":{}}")"
echo "[4/7] Unsupported runtime rejection (csv.analyze on rust) -> HTTP $BAD_CODE"
[ "$BAD_CODE" = "422" ] || [ "$BAD_CODE" = "400" ]

# 5. Image resize & Rust-only thumbnail + transform using sample asset
SAMPLE_IMG="testdata/sample-editorial.png"
if [ ! -f "$SAMPLE_IMG" ]; then
  SAMPLE_IMG="$(find testdata -name '*.png' | head -n 1)"
fi
IMG_ART="$(curl -sf -X POST "$API_URL/api/v1/artifacts" -F "file=@$SAMPLE_IMG" | jq -r '.id')"

RS_RESIZE_ID="$(curl -sf -X POST "$API_URL/api/v1/jobs" -H 'Content-Type: application/json' \
  -d "{\"type\":\"image.resize\",\"input_artifact_id\":\"$IMG_ART\",\"requested_runtime\":\"rust\",\"payload\":{\"width\":320,\"preserve_aspect_ratio\":true}}" | jq -r '.id')"
RS_RESIZE="$(poll_job "$RS_RESIZE_ID")"
RS_OUT_ART="$(echo "$RS_RESIZE" | jq -r '.output_artifact_id')"
curl -sf "$API_URL/api/v1/artifacts/$RS_OUT_ART/download" -o "$TMP_DIR/rust_resized.png"
[ -s "$TMP_DIR/rust_resized.png" ]
echo "[5/7] Rust image.resize + Go API artifact download -> $(stat -c%s "$TMP_DIR/rust_resized.png") bytes"

# 6. Rust-only image.thumbnail & image.transform
THUMB_ID="$(curl -sf -X POST "$API_URL/api/v1/jobs" -H 'Content-Type: application/json' \
  -d "{\"type\":\"image.thumbnail\",\"input_artifact_id\":\"$IMG_ART\",\"requested_runtime\":\"auto\",\"payload\":{\"size\":128}}" | jq -r '.id')"
THUMB_RES="$(poll_job "$THUMB_ID")"
TRANS_ID="$(curl -sf -X POST "$API_URL/api/v1/jobs" -H 'Content-Type: application/json' \
  -d "{\"type\":\"image.transform\",\"input_artifact_id\":\"$IMG_ART\",\"requested_runtime\":\"rust\",\"payload\":{\"rotate\":90,\"grayscale\":true}}" | jq -r '.id')"
TRANS_RES="$(poll_job "$TRANS_ID")"
echo "[6/7] Rust image.thumbnail ($(echo "$THUMB_RES" | jq -r '.status')) & image.transform ($(echo "$TRANS_RES" | jq -r '.status'))"
[ "$(echo "$THUMB_RES" | jq -r '.status')" = "succeeded" ] && [ "$(echo "$TRANS_RES" | jq -r '.status')" = "succeeded" ]

# 7. Rust dataset.inspect with duplicate detection + JSON/CSV manifests
IMG_ART_DUP="$(curl -sf -X POST "$API_URL/api/v1/artifacts" -F "file=@$SAMPLE_IMG" | jq -r '.id')"
DS_ID="$(curl -sf -X POST "$API_URL/api/v1/jobs" -H 'Content-Type: application/json' \
  -d "{\"type\":\"dataset.inspect\",\"requested_runtime\":\"rust\",\"payload\":{\"artifact_ids\":[\"$IMG_ART\",\"$IMG_ART_DUP\"],\"compute_rgb_stats\":true}}" | jq -r '.id')"
DS_RES="$(poll_job "$DS_ID")"
DUP_COUNT="$(echo "$DS_RES" | jq -r '.result.duplicate_groups | length')"
CSV_ART="$(echo "$DS_RES" | jq -r '.result.csv_artifact_id')"
curl -sf "$API_URL/api/v1/artifacts/$CSV_ART/download" -o "$TMP_DIR/manifest.csv"
[ "$DUP_COUNT" -ge 1 ] && [ -s "$TMP_DIR/manifest.csv" ]
echo "[7/7] Rust dataset.inspect -> duplicates=$DUP_COUNT, manifest.csv=$(wc -l < "$TMP_DIR/manifest.csv") lines"

echo "=== ALL CROSS-RUNTIME VERIFICATION CHECKS PASSED ==="
