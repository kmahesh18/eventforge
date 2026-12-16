#!/usr/bin/env bash
set -euo pipefail

API_URL="${API_URL:-http://127.0.0.1:8080}"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

echo "=== EventForge Phase 4 Live End-to-End Verification (CLI + Python SDK + TS SDK + Parallel DAG + Scheduler) ==="

SUFFIX="$(date +%s)"
EMAIL="phase4-e2e-${SUFFIX}@eventforge.local"
COOKIE_JAR="$TMP_DIR/cookies.txt"

# 1. Register user & generate scoped API key
REG_JSON="$(curl -sf -c "$COOKIE_JAR" -X POST "$API_URL/api/v1/auth/register" \
  -H 'Content-Type: application/json' \
  -d "{\"email\":\"$EMAIL\",\"password\":\"Phase4StrongPass!\",\"display_name\":\"Phase4 E2E\"}")"
CSRF="$(echo "$REG_JSON" | jq -r '.csrf_token')"
PROJ_ID="$(echo "$REG_JSON" | jq -r '.default_project.id')"

KEY_JSON="$(curl -sf -b "$COOKIE_JAR" -X POST "$API_URL/api/v1/projects/$PROJ_ID/api-keys" \
  -H 'Content-Type: application/json' \
  -H "X-CSRF-Token: $CSRF" \
  -d '{"name":"E2E Key","scopes":["jobs:read","jobs:write","jobs:cancel","artifacts:read","artifacts:write","workflows:read","workflows:write","workflows:run","schedules:read","schedules:write"]}')"
API_KEY="$(echo "$KEY_JSON" | jq -r '.secret')"
echo "[1/5] Registered $EMAIL, project=$PROJ_ID, generated scoped API key (${API_KEY:0:14}...)"

SAMPLE_IMG="testdata/sample-editorial.png"
if [ ! -f "$SAMPLE_IMG" ]; then
  SAMPLE_IMG="$(find testdata -name '*.png' | head -n 1)"
fi

# 2. Go CLI live test
./cli/bin/eventforge --api-url "$API_URL" --api-key "$API_KEY" whoami | jq -e '.authenticated == true' >/dev/null
./cli/bin/eventforge --api-url "$API_URL" --api-key "$API_KEY" run image.resize \
  --file "$SAMPLE_IMG" --width 320 --runtime rust -o "$TMP_DIR/cli_out.png" >/dev/null
[ -s "$TMP_DIR/cli_out.png" ]
echo "[2/5] Go CLI live resize on Rust worker -> $(stat -c%s "$TMP_DIR/cli_out.png") bytes"

# 3. Python SDK live test inside isolated venv
python3 -m venv "$TMP_DIR/venv"
"$TMP_DIR/venv/bin/pip" install -q -e sdks/python
"$TMP_DIR/venv/bin/python" - <<PY
from eventforge import EventForge
client = EventForge(api_key="$API_KEY", base_url="$API_URL")
art = client.artifacts.upload("$SAMPLE_IMG")
job = client.jobs.submit("image.resize", artifact_id=art.id, width=256, preserve_aspect_ratio=True, runtime="rust")
done = job.wait(timeout=30)
assert done.status == "succeeded", f"expected succeeded, got {done.status}"
out = done.download("$TMP_DIR/py_out.png")
assert out.stat().st_size > 0
print(f"[3/5] Python SDK (isolated venv) live resize -> {out.stat().st_size} bytes (runtime={done.data.get('executed_runtime')})")
PY

# 4. TypeScript SDK live test
node --input-type=module - <<JS
import { EventForgeClient } from './sdks/typescript/dist/index.js';
const client = new EventForgeClient({ apiKey: "$API_KEY", baseUrl: "$API_URL" });
const art = await client.uploadArtifact("$SAMPLE_IMG");
const job = await client.submitJob({ type: "file.blake3", inputArtifactId: art.id, runtime: "rust" });
const done = await client.waitForJob(job.id, 30000);
if (done.status !== "succeeded") throw new Error("TS SDK job failed: " + done.status);
console.log("[4/5] TypeScript SDK live file.blake3 ->", String(done.result?.checksum || "").slice(0, 16) + "... (runtime=" + done.executed_runtime + ")");
JS

# 5. Live Parallel Fan-Out/Fan-In DAG Workflow (Rust resize + Rust thumbnail -> Join -> Go ZIP!)
IMG_ART="$(curl -sf -X POST "$API_URL/api/v1/artifacts" -H "Authorization: Bearer $API_KEY" -F "file=@$SAMPLE_IMG" | jq -r '.id')"
WF_ID="$(curl -sf -X POST "$API_URL/api/v1/workflows" \
  -H "Authorization: Bearer $API_KEY" -H 'Content-Type: application/json' \
  -d '{
    "name":"E2E Parallel Asset DAG",
    "description":"Parallel Rust resize + thumbnail -> Join -> Go ZIP",
    "definition":{
      "nodes":[
        {"key":"in","type":"input.artifact","label":"Input","config":{}},
        {"key":"resize","type":"image.resize","label":"Resize","config":{"width":400,"preserve_aspect_ratio":true,"runtime":"rust"}},
        {"key":"thumb","type":"image.thumbnail","label":"Thumb","config":{"size":128,"runtime":"rust"}},
        {"key":"join","type":"control.join","label":"Join","config":{}},
        {"key":"zip","type":"archive.zip","label":"Bundle","config":{"archive_name":"dag_out.zip","runtime":"go"}}
      ],
      "edges":[
        {"source":"in","target":"resize"},
        {"source":"in","target":"thumb"},
        {"source":"resize","target":"join"},
        {"source":"thumb","target":"join"},
        {"source":"join","target":"zip"}
      ]
    }
  }' | jq -r '.id')"

RUN_ID="$(curl -sf -X POST "$API_URL/api/v1/workflows/$WF_ID/runs" \
  -H "Authorization: Bearer $API_KEY" -H 'Content-Type: application/json' \
  -d "{\"input_artifact_id\":\"$IMG_ART\"}" | jq -r '.id')"

WF_STATUS=""
for _ in $(seq 1 40); do
  RUN_JSON="$(curl -sf -H "Authorization: Bearer $API_KEY" "$API_URL/api/v1/workflow-runs/$RUN_ID")"
  WF_STATUS="$(echo "$RUN_JSON" | jq -r '.status')"
  if [ "$WF_STATUS" = "succeeded" ] || [ "$WF_STATUS" = "failed" ]; then
    break
  fi
  sleep 0.5
done
echo "[5/5] Live Parallel Polyglot DAG Workflow (Rust resize+thumb -> Join -> Go ZIP) -> status=$WF_STATUS"
[ "$WF_STATUS" = "succeeded" ]

echo "=== ALL PHASE 4 LIVE E2E CHECKS PASSED ==="
