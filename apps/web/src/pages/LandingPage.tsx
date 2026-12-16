import { useState } from 'react';
import { Link } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { ArrowRight, ArrowUpRight, Check, Copy, Play } from 'lucide-react';
import { motion } from 'motion/react';
import { ConceptualFlowGraphic } from '../components/PipelineCanvas';
import { StatusPill } from '../components/StatusPill';
import { artifactDownloadUrl, getJob, runDemoJob } from '../lib/api';
import { formatBytes, formatDurationMs, shortId } from '../lib/format';

const CURL_EXAMPLE = `curl -X POST http://127.0.0.1:8080/api/v1/jobs \\
  -H "Content-Type: application/json" \\
  -H "Idempotency-Key: resize-hero-001" \\
  -d '{
    "type": "image.resize",
    "input_artifact_id": "<uploaded-artifact-uuid>",
    "payload": { "width": 800, "preserve_aspect_ratio": true }
  }'`;

export function LandingPage() {
  const [demoJobId, setDemoJobId] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [demoError, setDemoError] = useState<string | null>(null);
  const [copiedCurl, setCopiedCurl] = useState(false);

  const demoJobQuery = useQuery({
    queryKey: ['job', demoJobId],
    queryFn: () => getJob(demoJobId!),
    enabled: Boolean(demoJobId),
    refetchInterval: (query) => {
      const status = query.state.data?.status;
      if (!status || status === 'pending' || status === 'queued' || status === 'running') {
        return 700;
      }
      return false;
    },
  });

  const handleRunDemo = async () => {
    setSubmitting(true);
    setDemoError(null);
    try {
      const job = await runDemoJob();
      setDemoJobId(job.id);
    } catch (err) {
      setDemoError(err instanceof Error ? err.message : 'Unable to reach EventForge API');
    } finally {
      setSubmitting(false);
    }
  };

  const handleCopyCurl = async () => {
    await navigator.clipboard.writeText(CURL_EXAMPLE);
    setCopiedCurl(true);
    setTimeout(() => setCopiedCurl(false), 1800);
  };

  const demoJob = demoJobQuery.data;

  return (
    <div className="space-y-24 pb-12">
      {/* Editorial Hero */}
      <section className="pt-6 sm:pt-12">
        <div className="grid grid-cols-1 items-end gap-10 lg:grid-cols-12">
          <motion.div
            initial={{ opacity: 0, y: 14 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.45 }}
            className="lg:col-span-8"
          >
            <p className="font-mono text-xs uppercase tracking-[0.14em] text-[var(--ef-muted)]">
              Distributed Background Job Platform · Go · PostgreSQL · RabbitMQ
            </p>
            <h1 className="text-display-xl mt-5 text-[var(--ef-ink)]">
              Give your backend
              <br />
              <span className="italic text-[var(--ef-accent)]">room to breathe.</span>
            </h1>
          </motion.div>

          <motion.div
            initial={{ opacity: 0, y: 14 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.45, delay: 0.08 }}
            className="space-y-6 lg:col-span-4 lg:pb-2"
          >
            <p className="text-[15px] leading-relaxed text-[var(--ef-ink-secondary)]">
              Offload heavy file and image work into a transactional outbox, deliver reliably over
              RabbitMQ, and stream every state transition back to your browser in real time.
            </p>
            <div className="flex flex-wrap items-center gap-3">
              <Link
                to="/workspace"
                className="inline-flex items-center gap-2 rounded-full bg-[var(--ef-ink)] px-5 py-2.5 text-sm font-medium text-[var(--ef-bg)] transition-opacity hover:opacity-90"
              >
                Open workspace
                <ArrowRight className="h-4 w-4" />
              </Link>
              <button
                type="button"
                onClick={handleRunDemo}
                disabled={submitting}
                className="inline-flex items-center gap-2 rounded-full border border-[var(--ef-accent)] bg-[var(--ef-accent-soft)] px-5 py-2.5 text-sm font-medium text-[var(--ef-accent)] transition-colors hover:bg-[var(--ef-accent)] hover:text-white disabled:opacity-60"
              >
                <Play className="h-3.5 w-3.5 fill-current" />
                {submitting ? 'Submitting...' : 'Run a demo job'}
              </button>
            </div>
          </motion.div>
        </div>

        {/* Live Demo Execution Banner (only appears when user triggers a real demo job) */}
        {(demoError || demoJob) && (
          <motion.div
            initial={{ opacity: 0, y: 8 }}
            animate={{ opacity: 1, y: 0 }}
            className="mt-8 rounded-2xl border border-[var(--ef-border-strong)] bg-[var(--ef-surface-elevated)] p-5"
          >
            {demoError ? (
              <p className="text-sm text-[var(--ef-danger)]">
                Could not submit demo job: {demoError}. Ensure the local API is running on{' '}
                <code className="font-mono">127.0.0.1:8080</code>.
              </p>
            ) : demoJob ? (
              <div className="flex flex-col justify-between gap-4 sm:flex-row sm:items-center">
                <div className="space-y-1">
                  <div className="flex flex-wrap items-center gap-2.5">
                    <span className="font-mono text-xs uppercase tracking-[0.1em] text-[var(--ef-muted)]">
                      Live Demo Execution
                    </span>
                    <StatusPill status={demoJob.status} />
                    <span className="font-mono text-xs text-[var(--ef-muted)]">
                      #{shortId(demoJob.id)}
                    </span>
                  </div>
                  <p className="text-sm text-[var(--ef-ink-secondary)]">
                    Resized <span className="font-mono">eventforge-editorial-sample.png</span> to
                    480px width
                    {demoJob.assigned_worker && (
                      <>
                        {' '}
                        on <span className="font-mono">{demoJob.assigned_worker}</span>
                      </>
                    )}
                    {demoJob.execution_ms != null && (
                      <> in {formatDurationMs(demoJob.execution_ms)}</>
                    )}
                    .
                  </p>
                </div>

                <div className="flex items-center gap-3">
                  {demoJob.output_artifact_id && (
                    <a
                      href={artifactDownloadUrl(demoJob.output_artifact_id)}
                      className="rounded-full border border-[var(--ef-border-strong)] px-3.5 py-1.5 text-xs font-medium text-[var(--ef-ink)] hover:bg-[var(--ef-surface)]"
                    >
                      Download ({formatBytes(demoJob.output_artifact?.byte_size)})
                    </a>
                  )}
                  <Link
                    to={`/jobs/${demoJob.id}`}
                    className="inline-flex items-center gap-1 rounded-full bg-[var(--ef-ink)] px-4 py-1.5 text-xs font-medium text-[var(--ef-bg)]"
                  >
                    Inspect timeline
                    <ArrowUpRight className="h-3.5 w-3.5" />
                  </Link>
                </div>
              </div>
            ) : null}
          </motion.div>
        )}

        {/* Conceptual Interactive Pipeline Graphic */}
        <div className="mt-12">
          <ConceptualFlowGraphic />
        </div>
      </section>

      {/* Section 2: How Background Jobs Work */}
      <section className="border-t border-[var(--ef-border)] pt-14">
        <div className="max-w-xl">
          <span className="font-mono text-xs uppercase tracking-[0.12em] text-[var(--ef-muted)]">
            01 · Architecture
          </span>
          <h2 className="text-display-lg mt-2 text-[var(--ef-ink)]">
            Authoritative state, <span className="italic">decoupled</span> execution.
          </h2>
        </div>

        <div className="mt-10 grid grid-cols-1 gap-10 md:grid-cols-3">
          {[
            {
              step: 'I.',
              title: 'Atomic Outbox Persistence',
              body: 'Every submission writes the job record, initial timeline event, and outbox row inside one PostgreSQL transaction — zero lost jobs if the broker blinks.',
            },
            {
              step: 'II.',
              title: 'Confirmed RabbitMQ Delivery',
              body: 'An independent publisher relays pending outbox rows with broker publisher confirms, durable queues, and race-safe state transitions.',
            },
            {
              step: 'III.',
              title: 'Fenced Worker Execution',
              body: 'Workers claim jobs with unique lease tokens, process with bounded concurrency, acknowledge only after durable finalization, and stream live updates over SSE.',
            },
          ].map((item) => (
            <div key={item.step} className="border-t border-[var(--ef-border)] pt-5">
              <span className="font-editorial text-2xl italic text-[var(--ef-accent)]">
                {item.step}
              </span>
              <h3 className="mt-2 text-lg font-medium text-[var(--ef-ink)]">{item.title}</h3>
              <p className="mt-2 text-sm leading-relaxed text-[var(--ef-muted)]">{item.body}</p>
            </div>
          ))}
        </div>
      </section>

      {/* Section 3: Supported Operations */}
      <section className="border-t border-[var(--ef-border)] pt-14">
        <div className="flex flex-wrap items-end justify-between gap-4">
          <div>
            <span className="font-mono text-xs uppercase tracking-[0.12em] text-[var(--ef-muted)]">
              02 · Reference Workloads
            </span>
            <h2 className="text-display-lg mt-2 text-[var(--ef-ink)]">
              Three real handlers, <span className="italic">one generic engine.</span>
            </h2>
          </div>
          <Link
            to="/playground"
            className="inline-flex items-center gap-1.5 text-sm font-medium text-[var(--ef-accent)] hover:underline"
          >
            Try them in the Playground
            <ArrowRight className="h-4 w-4" />
          </Link>
        </div>

        <div className="mt-10 divide-y divide-[var(--ef-border)] border-y border-[var(--ef-border)]">
          {[
            {
              type: 'image.resize',
              name: 'Image Resize',
              summary: 'Catmull-Rom JPEG & PNG resampling with aspect ratio preservation, pixel guards, and side-by-side preview.',
            },
            {
              type: 'image.convert',
              name: 'Image Conversion',
              summary: 'PNG ↔ JPEG transcoding with configurable quality and intentional matte compositing for transparent pixels.',
            },
            {
              type: 'file.checksum',
              name: 'File Checksum',
              summary: 'Streamed constant-memory SHA-256 verification for arbitrary local uploads with copyable digest output.',
            },
          ].map((op) => (
            <Link
              key={op.type}
              to={`/playground?type=${op.type}`}
              className="group grid grid-cols-1 items-baseline gap-3 py-6 transition-colors hover:bg-[var(--ef-surface)]/50 sm:grid-cols-12 sm:px-3"
            >
              <span className="font-mono text-xs text-[var(--ef-accent)] sm:col-span-3">
                {op.type}
              </span>
              <span className="font-editorial text-2xl text-[var(--ef-ink)] sm:col-span-3">
                {op.name}
              </span>
              <span className="text-sm text-[var(--ef-muted)] sm:col-span-5">{op.summary}</span>
              <span className="flex justify-end text-[var(--ef-muted)] transition-transform group-hover:translate-x-1 group-hover:text-[var(--ef-ink)] sm:col-span-1">
                <ArrowRight className="h-4 w-4" />
              </span>
            </Link>
          ))}
        </div>
      </section>

      {/* Section 4: Developer Integration + Local Setup */}
      <section className="grid grid-cols-1 gap-12 border-t border-[var(--ef-border)] pt-14 lg:grid-cols-12">
        <div className="space-y-4 lg:col-span-5">
          <span className="font-mono text-xs uppercase tracking-[0.12em] text-[var(--ef-muted)]">
            03 · Local-First Workflow
          </span>
          <h2 className="text-display-md text-[var(--ef-ink)]">
            Zero cloud lock-in. Runs cleanly on a single laptop.
          </h2>
          <p className="text-sm leading-relaxed text-[var(--ef-muted)]">
            PostgreSQL and RabbitMQ run in Docker bound strictly to{' '}
            <code className="font-mono text-[var(--ef-ink)]">127.0.0.1</code>. Scale workers up or
            kill them mid-flight to observe real at-least-once recovery.
          </p>
          <div className="rounded-xl border border-[var(--ef-border)] bg-[var(--ef-surface)] p-4 font-mono text-xs leading-6 text-[var(--ef-ink)]">
            <div>$ make setup</div>
            <div>$ make dev</div>
            <div className="text-[var(--ef-muted)]"># Or run the entire stack in Docker:</div>
            <div>$ make up</div>
          </div>
        </div>

        <div className="lg:col-span-7">
          <div className="overflow-hidden rounded-2xl border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)]">
            <div className="flex items-center justify-between border-b border-[var(--ef-border)] px-4 py-2.5">
              <span className="font-mono text-[11px] uppercase tracking-[0.1em] text-[var(--ef-muted)]">
                Submit an Idempotent Job · HTTP 202
              </span>
              <button
                type="button"
                onClick={handleCopyCurl}
                className="inline-flex items-center gap-1.5 font-mono text-xs text-[var(--ef-muted)] hover:text-[var(--ef-ink)]"
              >
                {copiedCurl ? <Check className="h-3.5 w-3.5 text-[var(--ef-sage)]" /> : <Copy className="h-3.5 w-3.5" />}
                {copiedCurl ? 'Copied' : 'Copy'}
              </button>
            </div>
            <pre className="overflow-x-auto p-5 font-mono text-xs leading-relaxed text-[var(--ef-ink)]">
              <code>{CURL_EXAMPLE}</code>
            </pre>
          </div>
        </div>
      </section>
    </div>
  );
}
