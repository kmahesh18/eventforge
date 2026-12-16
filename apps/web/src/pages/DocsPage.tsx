import { useState } from 'react';
import { Check, Copy } from 'lucide-react';
import { API_BASE_URL } from '../lib/api';

function CodeBlock({ title, code }: { title: string; code: string }) {
  const [copied, setCopied] = useState(false);
  const handleCopy = async () => {
    await navigator.clipboard.writeText(code);
    setCopied(true);
    setTimeout(() => setCopied(false), 1800);
  };
  return (
    <div className="overflow-hidden rounded-xl border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)]">
      <div className="flex items-center justify-between border-b border-[var(--ef-border)] px-4 py-2">
        <span className="font-mono text-[11px] uppercase tracking-[0.08em] text-[var(--ef-muted)]">
          {title}
        </span>
        <button
          type="button"
          onClick={handleCopy}
          className="inline-flex items-center gap-1 font-mono text-xs text-[var(--ef-muted)] hover:text-[var(--ef-ink)]"
        >
          {copied ? <Check className="h-3.5 w-3.5 text-[var(--ef-sage)]" /> : <Copy className="h-3.5 w-3.5" />}
          {copied ? 'Copied' : 'Copy'}
        </button>
      </div>
      <pre className="overflow-x-auto p-4 font-mono text-xs leading-relaxed text-[var(--ef-ink)]">
        <code>{code}</code>
      </pre>
    </div>
  );
}

export function DocsPage() {
  return (
    <div className="max-w-4xl space-y-12">
      <header>
        <span className="font-mono text-xs uppercase tracking-[0.12em] text-[var(--ef-muted)]">
          Developer Reference · Phase 1 REST &amp; SSE API
        </span>
        <h1 className="text-display-lg mt-1 text-[var(--ef-ink)]">
          API &amp; execution <span className="italic">lifecycle.</span>
        </h1>
        <p className="mt-3 text-sm leading-relaxed text-[var(--ef-ink-secondary)]">
          EventForge exposes a versioned localhost REST API at{' '}
          <code className="font-mono text-[var(--ef-ink)]">{API_BASE_URL}</code> and a live
          Server-Sent Events stream for real-time job updates. Phase 1 is single-user and
          localhost-only; language SDKs are planned for Phase 6.
        </p>
      </header>

      <section className="space-y-4">
        <h2 className="font-editorial text-3xl text-[var(--ef-ink)]">1. Upload an Artifact</h2>
        <p className="text-sm text-[var(--ef-muted)]">
          Upload files first via multipart form data. EventForge sniffs the real media type,
          computes a streaming SHA-256 digest, and returns a server-managed artifact UUID.
        </p>
        <CodeBlock
          title="POST /api/v1/artifacts"
          code={`curl -X POST ${API_BASE_URL}/api/v1/artifacts \\
  -F "file=@./sample.png"`}
        />
      </section>

      <section className="space-y-4">
        <h2 className="font-editorial text-3xl text-[var(--ef-ink)]">2. Create a Job</h2>
        <p className="text-sm text-[var(--ef-muted)]">
          Returns <code className="font-mono">202 Accepted</code> once persisted atomically with
          its outbox event. Include <code className="font-mono">Idempotency-Key</code> to safely
          retry network requests; reusing a key with a different payload returns{' '}
          <code className="font-mono">409 Conflict</code>.
        </p>
        <CodeBlock
          title="POST /api/v1/jobs"
          code={`curl -X POST ${API_BASE_URL}/api/v1/jobs \\
  -H "Content-Type: application/json" \\
  -H "Idempotency-Key: resize-sample-001" \\
  -d '{
    "type": "image.resize",
    "input_artifact_id": "<ARTIFACT_UUID>",
    "payload": {
      "width": 640,
      "preserve_aspect_ratio": true
    }
  }'`}
        />
      </section>

      <section className="space-y-4">
        <h2 className="font-editorial text-3xl text-[var(--ef-ink)]">
          3. Check Status, Events &amp; Download
        </h2>
        <CodeBlock
          title="GET /api/v1/jobs/{id} & Download"
          code={`# Inspect job state & timing
curl ${API_BASE_URL}/api/v1/jobs/<JOB_UUID>

# Fetch persisted event timeline
curl ${API_BASE_URL}/api/v1/jobs/<JOB_UUID>/events

# Download processed output artifact
curl -OJ ${API_BASE_URL}/api/v1/artifacts/<OUTPUT_ARTIFACT_UUID>/download`}
        />
      </section>

      <section className="space-y-4">
        <h2 className="font-editorial text-3xl text-[var(--ef-ink)]">
          4. Cancel, Retry &amp; Live SSE Stream
        </h2>
        <CodeBlock
          title="Lifecycle Controls & Server-Sent Events"
          code={`# Cancel a pending, queued, or running job (race-safe)
curl -X POST ${API_BASE_URL}/api/v1/jobs/<JOB_UUID>/cancel

# Retry a failed or cancelled job
curl -X POST ${API_BASE_URL}/api/v1/jobs/<JOB_UUID>/retry

# Stream live job transitions with Last-Event-ID replay support
curl -N -H "Last-Event-ID: 0" "${API_BASE_URL}/api/v1/events/stream"`}
        />
      </section>

      <section className="space-y-4 border-t border-[var(--ef-border)] pt-8">
        <h2 className="font-editorial text-3xl text-[var(--ef-ink)]">
          Job State Machine &amp; Delivery Semantics
        </h2>
        <div className="rounded-xl border border-[var(--ef-border)] bg-[var(--ef-surface)] p-5 font-mono text-xs leading-7 text-[var(--ef-ink)]">
          <div>pending   ──▶ queued    (Outbox publisher confirms RabbitMQ publish)</div>
          <div>pending   ──▶ running   (Fast worker claims before publisher finishes queued update)</div>
          <div>queued    ──▶ running   (Worker atomically claims with fenced lease_token)</div>
          <div>running   ──▶ succeeded (Fenced finalization commits result + output artifact)</div>
          <div>running   ──▶ failed    (Handler error or lease expired past max_attempts)</div>
          <div>running   ──▶ pending   (Abandoned lease reclaimed by reaper)</div>
          <div>any active ─▶ cancelled (Race-safe user cancel; stale workers are fenced out)</div>
          <div>failed|cancelled ─▶ pending (Manual retry enqueues a fresh outbox row)</div>
        </div>
        <p className="text-sm text-[var(--ef-muted)]">
          EventForge provides <strong>at-least-once delivery</strong> over RabbitMQ combined with
          PostgreSQL lease fencing and idempotent worker claims so duplicate deliveries never
          corrupt or re-execute completed jobs.
        </p>
      </section>
    </div>
  );
}
