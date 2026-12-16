# EventForge — Phase 4 Hands-On Labs

Practice every Phase 4 capability directly against your running local EventForge stack (`make dev-mixed`). Reference solutions live separately in `docs/learning/PHASE4_LAB_SOLUTIONS.md`.

### Lab 1: Register Two Users & Observe Tenant Isolation
1. Open `http://127.0.0.1:5173/register` and create **Alice** (`alice@lab.local`).
2. In a private/incognito window (or via `curl` with a second cookie jar), register **Bob** (`bob@lab.local`).
3. As Alice, submit a demo job (`POST /api/v1/demo`) and copy its UUID.
4. As Bob, request `GET /api/v1/jobs/<alice-job-id>`.
- **Expected**: HTTP `403 Forbidden` (`job does not belong to active project`).

### Lab 2: Create & Revoke a Scoped API Key
1. Go to `http://127.0.0.1:5173/developers`, generate a key (`Local Lab`), and copy the one-time `ef_live_...` secret.
2. Verify it works: `curl -sf -H "Authorization: Bearer $KEY" http://127.0.0.1:8080/api/v1/auth/me | jq .`
3. Click **Revoke** in the UI and repeat the `curl` call.
- **Expected**: HTTP `401 Unauthorized` (`INVALID_API_KEY`).

### Lab 3: Submit a Job via Go CLI
```bash
./cli/bin/eventforge --api-key "$KEY" run image.resize \
  --file testdata/sample-editorial.png --width 320 --runtime rust -o /tmp/cli_resized.png
```
- **Expected**: `cli_resized.png` created from the Rust worker output.

### Lab 4: Submit a Job via Python SDK (Isolated Venv)
```bash
python3 -m venv /tmp/ef_py && /tmp/ef_py/bin/pip install -e sdks/python
/tmp/ef_py/bin/python -c '
from eventforge import EventForge
c = EventForge(api_key="'"$KEY"'")
a = c.artifacts.upload("testdata/sample-editorial.png")
j = c.jobs.submit("image.resize", artifact_id=a.id, width=256, runtime="rust").wait()
print(j.status, j.data.get("executed_runtime"))
'
```

### Lab 5: Submit a Job via TypeScript SDK
```bash
node --input-type=module -e '
import { EventForgeClient } from "./sdks/typescript/dist/index.js";
const c = new EventForgeClient({ apiKey: process.env.KEY });
const a = await c.uploadArtifact("testdata/sample-editorial.png");
const j = await c.submitJob({ type: "file.blake3", inputArtifactId: a.id, runtime: "rust" });
console.log(await c.waitForJob(j.id));
'
```

### Lab 6: Build & Run a Parallel Polyglot DAG Workflow
1. Open `http://127.0.0.1:5173/workflows`, click the **Asset** template (`Input → Parallel Resize + Thumbnail → Join → ZIP`).
2. Attach `testdata/sample-editorial.png`, click **Save Workflow**, then **Run DAG**.
3. Watch nodes turn vermilion (`running`) and sage (`succeeded`) across both Rust and Go workers.

### Lab 7: Introduce a Dependency Cycle & Observe Rejection
1. Connect the output of `Bundle ZIP` back to `Input Asset` in the React Flow canvas and click **Validate DAG**.
- **Expected**: `workflow contains a dependency cycle (must be a valid DAG)` (HTTP 422).

### Lab 8: Schedule a Recurring Workflow & Verify Recovery
1. Open `http://127.0.0.1:5173/schedules`, create an `interval` (60s) or `cron` (`Asia/Kolkata`) schedule targeting your saved workflow, and click **Preview next 5**.
2. Click **Run now**, inspect PostgreSQL `SELECT * FROM schedule_runs ORDER BY triggered_at DESC LIMIT 5;`.
3. Restart `publisher` in `tmux` and observe zero duplicate runs (`UNIQUE (schedule_id, scheduled_for)`).

### Lab 9: Verify Signed HMAC-SHA256 Webhooks
Run the automated Phase 4 integration test demonstrating signed webhook delivery to an isolated local receiver:
```bash
set -a && source .env && set +a
cd backend && go test -v ./internal/integration -run TestPhase4MultiTenantIsolationAPIKeysWorkflowsAndWebhooks
```
