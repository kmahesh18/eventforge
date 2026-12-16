import { useState } from 'react';
import { Link, useParams } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  ArrowLeft,
  Ban,
  Check,
  ChevronDown,
  ChevronUp,
  Copy,
  Download,
  RotateCcw,
} from 'lucide-react';
import {
  artifactDownloadUrl,
  cancelJob,
  getJob,
  listJobEvents,
  retryJob,
} from '../lib/api';
import {
  formatBytes,
  formatDurationMs,
  formatTimestamp,
  jobTypeLabel,
} from '../lib/format';
import { StatusPill } from '../components/StatusPill';

export function JobDetailPage() {
  const { id } = useParams<{ id: string }>();
  const queryClient = useQueryClient();
  const [showRawJson, setShowRawJson] = useState(false);
  const [copiedHash, setCopiedHash] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);

  const jobQuery = useQuery({
    queryKey: ['job', id],
    queryFn: () => getJob(id!),
    enabled: Boolean(id),
    refetchInterval: (query) => {
      const s = query.state.data?.status;
      if (!s || s === 'pending' || s === 'queued' || s === 'running') return 800;
      return false;
    },
  });

  const eventsQuery = useQuery({
    queryKey: ['job-events', id],
    queryFn: () => listJobEvents(id!),
    enabled: Boolean(id),
    refetchInterval: () => {
      const s = jobQuery.data?.status;
      if (!s || s === 'pending' || s === 'queued' || s === 'running') return 1000;
      return false;
    },
  });

  const cancelMutation = useMutation({
    mutationFn: () => cancelJob(id!),
    onSuccess: (updated) => {
      setActionError(null);
      queryClient.setQueryData(['job', id], updated);
      void queryClient.invalidateQueries({ queryKey: ['job-events', id] });
    },
    onError: (err) => setActionError(err instanceof Error ? err.message : 'Cancel failed'),
  });

  const retryMutation = useMutation({
    mutationFn: () => retryJob(id!),
    onSuccess: (updated) => {
      setActionError(null);
      queryClient.setQueryData(['job', id], updated);
      void queryClient.invalidateQueries({ queryKey: ['job-events', id] });
    },
    onError: (err) => setActionError(err instanceof Error ? err.message : 'Retry failed'),
  });

  if (jobQuery.isLoading) {
    return (
      <div className="py-16 text-center font-mono text-xs text-[var(--ef-muted)]">
        Loading job details...
      </div>
    );
  }

  if (jobQuery.isError || !jobQuery.data) {
    return (
      <div className="space-y-4 py-12">
        <Link
          to="/jobs"
          className="inline-flex items-center gap-1.5 font-mono text-xs text-[var(--ef-muted)] hover:text-[var(--ef-ink)]"
        >
          <ArrowLeft className="h-3.5 w-3.5" />
          Back to job history
        </Link>
        <div className="rounded-xl border border-[var(--ef-danger)] bg-[var(--ef-danger-soft)] p-5 text-sm text-[var(--ef-danger)]">
          Job not found or API unavailable.
        </div>
      </div>
    );
  }

  const job = jobQuery.data;
  const events = eventsQuery.data ?? [];
  const canCancel =
    job.status === 'pending' ||
    job.status === 'queued' ||
    job.status === 'running' ||
    job.status === 'retry_wait';
  const canRetry =
    job.status === 'failed' || job.status === 'cancelled' || job.status === 'dead_lettered';

  const checksumValue =
    (job.type === 'file.checksum' || job.type === 'file.blake3') && job.result
      ? String(job.result.sha256 || job.result.checksum || '')
      : '';

  const handleCopyChecksum = async () => {
    if (!checksumValue) return;
    await navigator.clipboard.writeText(checksumValue);
    setCopiedHash(true);
    setTimeout(() => setCopiedHash(false), 1800);
  };

  return (
    <div className="space-y-10">
      <div>
        <Link
          to="/jobs"
          className="inline-flex items-center gap-1.5 font-mono text-xs text-[var(--ef-muted)] hover:text-[var(--ef-ink)]"
        >
          <ArrowLeft className="h-3.5 w-3.5" />
          All jobs
        </Link>

        <div className="mt-4 flex flex-wrap items-start justify-between gap-4">
          <div>
            <div className="flex flex-wrap items-center gap-3">
              <h1 className="text-display-lg text-[var(--ef-ink)]">{jobTypeLabel(job.type)}</h1>
              <StatusPill status={job.status} />
              {job.priority_label && (
                <span className="rounded-full border border-[var(--ef-border-strong)] px-2.5 py-0.5 font-mono text-[11px] uppercase text-[var(--ef-muted)]">
                  {job.priority_label}
                </span>
              )}
              {(job.executed_runtime || job.requested_runtime) && (
                <span
                  className="rounded-full px-2.5 py-0.5 font-mono text-[11px] uppercase"
                  style={{
                    backgroundColor:
                      (job.executed_runtime ?? job.requested_runtime) === 'rust'
                        ? 'color-mix(in srgb, var(--ef-accent) 14%, transparent)'
                        : 'color-mix(in srgb, var(--ef-sage) 16%, transparent)',
                    color:
                      (job.executed_runtime ?? job.requested_runtime) === 'rust'
                        ? 'var(--ef-accent)'
                        : 'var(--ef-sage)',
                  }}
                >
                  {job.executed_runtime
                    ? `ran on ${job.executed_runtime}`
                    : `runtime: ${job.requested_runtime}`}
                </span>
              )}
            </div>
            <div className="mt-1.5 flex flex-wrap items-center gap-3 font-mono text-xs text-[var(--ef-muted)]">
              <button
                type="button"
                onClick={() => void navigator.clipboard.writeText(job.id)}
                className="inline-flex items-center gap-1 hover:text-[var(--ef-ink)]"
                title="Copy Job UUID"
              >
                {job.id}
                <Copy className="h-3 w-3" />
              </button>
              {job.batch_id && (
                <Link to={`/batches/${job.batch_id}`} className="text-[var(--ef-accent)] hover:underline">
                  Batch #{job.batch_id.slice(0, 8)}
                </Link>
              )}
              {job.replayed_from_job_id && (
                <Link
                  to={`/jobs/${job.replayed_from_job_id}`}
                  className="text-[var(--ef-sage)] hover:underline"
                >
                  Replayed from #{job.replayed_from_job_id.slice(0, 8)}
                </Link>
              )}
            </div>
          </div>

          <div className="flex items-center gap-2.5">
            {canCancel && (
              <button
                type="button"
                disabled={cancelMutation.isPending}
                onClick={() => cancelMutation.mutate()}
                className="inline-flex items-center gap-1.5 rounded-full border border-[var(--ef-danger)] px-4 py-2 text-xs font-medium text-[var(--ef-danger)] hover:bg-[var(--ef-danger-soft)] disabled:opacity-50"
              >
                <Ban className="h-3.5 w-3.5" />
                Cancel job
              </button>
            )}
            {canRetry && (
              <button
                type="button"
                disabled={retryMutation.isPending}
                onClick={() => retryMutation.mutate()}
                className="inline-flex items-center gap-1.5 rounded-full bg-[var(--ef-accent)] px-4 py-2 text-xs font-medium text-white hover:bg-[var(--ef-accent-hover)] disabled:opacity-50"
              >
                <RotateCcw className="h-3.5 w-3.5" />
                Retry job
              </button>
            )}
            {job.output_artifact_id && (
              <a
                href={artifactDownloadUrl(job.output_artifact_id)}
                className="inline-flex items-center gap-1.5 rounded-full bg-[var(--ef-sage)] px-4 py-2 text-xs font-medium text-white hover:opacity-95"
              >
                <Download className="h-3.5 w-3.5" />
                Download output
              </a>
            )}
          </div>
        </div>

        {actionError && (
          <p className="mt-3 text-xs text-[var(--ef-danger)]" role="alert">
            {actionError}
          </p>
        )}
      </div>

      {/* Inline Metadata Strip */}
      <section className="grid grid-cols-2 gap-6 border-y border-[var(--ef-border)] py-5 sm:grid-cols-6">
        <div>
          <span className="font-mono text-[11px] uppercase tracking-[0.08em] text-[var(--ef-muted)]">
            Submitted
          </span>
          <p className="mt-1 font-mono text-sm text-[var(--ef-ink)]">
            {formatTimestamp(job.created_at)}
          </p>
        </div>
        <div>
          <span className="font-mono text-[11px] uppercase tracking-[0.08em] text-[var(--ef-muted)]">
            Queue Wait
          </span>
          <p className="mt-1 font-mono text-sm text-[var(--ef-ink)]">
            {formatDurationMs(job.queue_wait_ms)}
          </p>
        </div>
        <div>
          <span className="font-mono text-[11px] uppercase tracking-[0.08em] text-[var(--ef-muted)]">
            Execution
          </span>
          <p className="mt-1 font-mono text-sm text-[var(--ef-ink)]">
            {formatDurationMs(job.execution_ms)}
          </p>
        </div>
        <div>
          <span className="font-mono text-[11px] uppercase tracking-[0.08em] text-[var(--ef-muted)]">
            Worker
          </span>
          <p className="mt-1 truncate font-mono text-sm text-[var(--ef-ink)]">
            {job.assigned_worker || '—'}
          </p>
        </div>
        <div>
          <span className="font-mono text-[11px] uppercase tracking-[0.08em] text-[var(--ef-muted)]">
            Attempts
          </span>
          <p className="mt-1 font-mono text-sm text-[var(--ef-ink)]">
            {job.attempt_count} / {job.max_attempts}
          </p>
        </div>
        <div>
          <span className="font-mono text-[11px] uppercase tracking-[0.08em] text-[var(--ef-muted)]">
            Timeout
          </span>
          <p className="mt-1 font-mono text-sm text-[var(--ef-ink)]">
            {job.timeout_seconds ?? 120}s
          </p>
        </div>
      </section>

      {/* Retry Schedule Banner */}
      {job.status === 'retry_wait' && job.next_retry_at && (
        <section className="rounded-2xl border border-[var(--ef-amber)] bg-[var(--ef-amber-soft)] p-5">
          <span className="font-mono text-xs uppercase tracking-[0.08em] text-[var(--ef-amber)]">
            Automatic Retry Scheduled · Next attempt at {formatTimestamp(job.next_retry_at)}
          </span>
          <p className="mt-1 text-sm text-[var(--ef-ink)]">
            Last error ({job.failure_class || 'transient'}): {job.error_message}
          </p>
        </section>
      )}

      {/* Failure / Dead-Letter Diagnostic */}
      {(job.status === 'failed' || job.status === 'dead_lettered') && (
        <section className="rounded-2xl border border-[var(--ef-danger)] bg-[var(--ef-danger-soft)] p-5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="font-mono text-xs uppercase tracking-[0.08em] text-[var(--ef-danger)]">
              {job.status === 'dead_lettered' ? 'Dead-Lettered' : 'Failure Diagnostic'} ·{' '}
              {job.failure_class || 'error'} · {job.error_code || 'ERROR'}
            </span>
            {job.status === 'dead_lettered' && (
              <Link to="/dead-letters" className="font-mono text-xs text-[var(--ef-danger)] underline">
                View in Dead Letters
              </Link>
            )}
          </div>
          <p className="mt-1.5 text-sm text-[var(--ef-ink)]">{job.error_message}</p>
        </section>
      )}

      {/* Attempt History */}
      {job.attempts && job.attempts.length > 0 && (
        <section className="space-y-3">
          <h2 className="font-editorial text-2xl text-[var(--ef-ink)]">Attempt history</h2>
          <div className="overflow-x-auto rounded-xl border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)]">
            <table className="w-full border-collapse text-left font-mono text-xs">
              <thead>
                <tr className="border-b border-[var(--ef-border)] text-[11px] uppercase text-[var(--ef-muted)]">
                  <th className="px-4 py-2.5 font-normal">#</th>
                  <th className="px-4 py-2.5 font-normal">Status</th>
                  <th className="px-4 py-2.5 font-normal">Worker</th>
                  <th className="px-4 py-2.5 font-normal">Duration</th>
                  <th className="px-4 py-2.5 font-normal">Error</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[var(--ef-border)]">
                {job.attempts.map((a) => (
                  <tr key={a.id}>
                    <td className="px-4 py-2.5 text-[var(--ef-ink)]">{a.attempt_number}</td>
                    <td className="px-4 py-2.5 uppercase text-[var(--ef-ink)]">{a.status}</td>
                    <td className="px-4 py-2.5 text-[var(--ef-muted)]">{a.worker_id || '—'}</td>
                    <td className="px-4 py-2.5 text-[var(--ef-muted)]">
                      {formatDurationMs(a.duration_ms)}
                    </td>
                    <td className="px-4 py-2.5 text-[var(--ef-danger)]">
                      {a.error_code ? `${a.error_code}: ${a.error_message || ''}` : '—'}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>
      )}

      {/* Main Content: Result + Event Timeline */}
      <div className="grid grid-cols-1 gap-10 lg:grid-cols-12">
        <div className="space-y-8 lg:col-span-7">
          {/* Processed Output Visual Comparison */}
          {job.output_artifact_id && job.type !== 'file.checksum' && (
            <section className="space-y-4">
              <h2 className="font-editorial text-2xl text-[var(--ef-ink)]">
                Original vs. Processed
              </h2>
              <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                {job.input_artifact_id && (
                  <figure className="rounded-xl border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] p-3">
                    <img
                      src={artifactDownloadUrl(job.input_artifact_id, true)}
                      alt="Original uploaded image"
                      className="h-52 w-full rounded-lg bg-[var(--ef-bg)] object-contain"
                    />
                    <figcaption className="mt-2.5 flex justify-between font-mono text-xs text-[var(--ef-muted)]">
                      <span>Original</span>
                      <span>{formatBytes(job.input_artifact?.byte_size)}</span>
                    </figcaption>
                  </figure>
                )}
                <figure className="rounded-xl border border-[var(--ef-sage)] bg-[var(--ef-surface-elevated)] p-3">
                  <img
                    src={artifactDownloadUrl(job.output_artifact_id, true)}
                    alt="Processed output image"
                    className="h-52 w-full rounded-lg bg-[var(--ef-bg)] object-contain"
                  />
                  <figcaption className="mt-2.5 flex justify-between font-mono text-xs text-[var(--ef-sage)]">
                    <span>Processed</span>
                    <span>{formatBytes(job.output_artifact?.byte_size)}</span>
                  </figcaption>
                </figure>
              </div>
            </section>
          )}

          {/* Checksum Result */}
          {checksumValue && (
            <section className="space-y-3 rounded-2xl border border-[var(--ef-sage)] bg-[var(--ef-sage-soft)] p-5">
              <div className="flex items-center justify-between">
                <span className="font-mono text-xs uppercase tracking-[0.08em] text-[var(--ef-sage)]">
                  SHA-256 Checksum
                </span>
                <button
                  type="button"
                  onClick={handleCopyChecksum}
                  className="inline-flex items-center gap-1.5 rounded-full border border-[var(--ef-sage)] px-3 py-1 font-mono text-xs text-[var(--ef-ink)]"
                >
                  {copiedHash ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
                  {copiedHash ? 'Copied' : 'Copy hash'}
                </button>
              </div>
              <p className="break-all font-mono text-sm text-[var(--ef-ink)]">{checksumValue}</p>
            </section>
          )}

          {/* Structured Result & Input Summary */}
          <section className="grid grid-cols-1 gap-6 sm:grid-cols-2">
            <div className="rounded-2xl border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] p-5">
              <h3 className="font-mono text-xs uppercase tracking-[0.08em] text-[var(--ef-muted)]">
                Input Parameters
              </h3>
              <dl className="mt-3 space-y-2 text-xs">
                {Object.entries(job.payload || {}).map(([k, v]) => (
                  <div key={k} className="flex justify-between gap-3 border-b border-[var(--ef-border)]/60 pb-1.5">
                    <dt className="font-mono text-[var(--ef-muted)]">{k}</dt>
                    <dd className="font-mono text-[var(--ef-ink)]">{String(v)}</dd>
                  </div>
                ))}
              </dl>
            </div>

            {job.result && (
              <div className="rounded-2xl border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] p-5">
                <h3 className="font-mono text-xs uppercase tracking-[0.08em] text-[var(--ef-muted)]">
                  Output Metadata
                </h3>
                <dl className="mt-3 space-y-2 text-xs">
                  {Object.entries(job.result).map(([k, v]) => (
                    <div key={k} className="flex justify-between gap-3 border-b border-[var(--ef-border)]/60 pb-1.5">
                      <dt className="font-mono text-[var(--ef-muted)]">{k}</dt>
                      <dd className="max-w-[180px] truncate font-mono text-[var(--ef-ink)]" title={String(v)}>
                        {String(v)}
                      </dd>
                    </div>
                  ))}
                </dl>
              </div>
            )}
          </section>

          {/* Expandable Raw Technical JSON */}
          <section className="border-t border-[var(--ef-border)] pt-4">
            <button
              type="button"
              onClick={() => setShowRawJson((v) => !v)}
              className="inline-flex items-center gap-1.5 font-mono text-xs text-[var(--ef-muted)] hover:text-[var(--ef-ink)]"
            >
              {showRawJson ? <ChevronUp className="h-4 w-4" /> : <ChevronDown className="h-4 w-4" />}
              {showRawJson ? 'Hide' : 'Inspect'} raw technical JSON
            </button>
            {showRawJson && (
              <pre className="mt-3 overflow-x-auto rounded-xl border border-[var(--ef-border)] bg-[var(--ef-surface)] p-4 font-mono text-xs text-[var(--ef-ink)]">
                {JSON.stringify(job, null, 2)}
              </pre>
            )}
          </section>
        </div>

        {/* Right: Visual Execution Timeline */}
        <aside className="lg:col-span-5">
          <div className="rounded-2xl border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] p-6">
            <h2 className="font-editorial text-2xl text-[var(--ef-ink)]">Execution timeline</h2>
            <p className="mt-1 font-mono text-xs text-[var(--ef-muted)]">
              Persisted in PostgreSQL · Replayed via SSE
            </p>

            <ol className="mt-6 space-y-5 border-l border-[var(--ef-border-strong)] pl-5">
              {events.map((ev) => (
                <li key={ev.seq} className="relative">
                  <span
                    className="absolute -left-[25px] top-1 h-2.5 w-2.5 rounded-full border-2 border-[var(--ef-surface-elevated)]"
                    style={{
                      backgroundColor:
                        ev.status === 'succeeded'
                          ? 'var(--ef-sage)'
                          : ev.status === 'failed'
                            ? 'var(--ef-danger)'
                            : ev.status === 'running'
                              ? 'var(--ef-accent)'
                              : 'var(--ef-amber)',
                    }}
                  />
                  <div className="flex items-baseline justify-between gap-2">
                    <span className="font-mono text-xs font-medium text-[var(--ef-ink)]">
                      {ev.event_type}
                    </span>
                    <span className="font-mono text-[11px] text-[var(--ef-muted)]">
                      {formatTimestamp(ev.created_at)}
                    </span>
                  </div>
                  <p className="mt-0.5 text-sm text-[var(--ef-ink-secondary)]">{ev.message}</p>
                  {ev.worker_id && (
                    <p className="mt-0.5 font-mono text-[11px] text-[var(--ef-muted)]">
                      worker: {ev.worker_id}
                    </p>
                  )}
                </li>
              ))}
            </ol>
          </div>
        </aside>
      </div>
    </div>
  );
}
