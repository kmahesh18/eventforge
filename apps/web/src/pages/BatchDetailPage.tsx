import { Link, useParams } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowLeft, ArrowRight, Ban, Download, RotateCcw } from 'lucide-react';
import {
  artifactDownloadUrl,
  batchDownloadZipUrl,
  cancelBatch,
  getBatch,
  retryBatchFailed,
} from '../lib/api';
import { formatDurationMs, jobTypeLabel, shortId } from '../lib/format';
import { StatusPill } from '../components/StatusPill';

export function BatchDetailPage() {
  const { id } = useParams<{ id: string }>();
  const queryClient = useQueryClient();

  const batchQuery = useQuery({
    queryKey: ['batch', id],
    queryFn: () => getBatch(id!),
    enabled: Boolean(id),
    refetchInterval: (q) => {
      const st = q.state.data?.status;
      if (!st || st === 'pending' || st === 'running') return 900;
      return false;
    },
  });

  const cancelMut = useMutation({
    mutationFn: () => cancelBatch(id!),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['batch', id] }),
  });

  const retryMut = useMutation({
    mutationFn: () => retryBatchFailed(id!),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['batch', id] }),
  });

  if (batchQuery.isLoading) {
    return (
      <div className="py-16 text-center font-mono text-xs text-[var(--ef-muted)]">
        Loading batch progress...
      </div>
    );
  }
  if (batchQuery.isError || !batchQuery.data) {
    return (
      <div className="space-y-4 py-12">
        <Link to="/batches" className="inline-flex items-center gap-1.5 font-mono text-xs text-[var(--ef-muted)]">
          <ArrowLeft className="h-3.5 w-3.5" /> Back to batches
        </Link>
        <div className="rounded-xl border border-[var(--ef-danger)] bg-[var(--ef-danger-soft)] p-5 text-sm text-[var(--ef-danger)]">
          Batch not found.
        </div>
      </div>
    );
  }

  const batch = batchQuery.data;
  const p = batch.progress;
  const failedTotal = p.failed + p.dead_lettered;
  const hasRemaining = p.waiting + p.running + p.retrying > 0;
  const elapsedMs = batch.completed_at
    ? new Date(batch.completed_at).getTime() - new Date(batch.created_at).getTime()
    : Date.now() - new Date(batch.created_at).getTime();

  return (
    <div className="space-y-10">
      <div>
        <Link
          to="/batches"
          className="inline-flex items-center gap-1.5 font-mono text-xs text-[var(--ef-muted)] hover:text-[var(--ef-ink)]"
        >
          <ArrowLeft className="h-3.5 w-3.5" />
          All batches
        </Link>

        <div className="mt-4 flex flex-wrap items-start justify-between gap-4">
          <div>
            <h1 className="text-display-lg text-[var(--ef-ink)]">{batch.name}</h1>
            <p className="mt-1 font-mono text-xs text-[var(--ef-muted)]">
              {batch.id} · {jobTypeLabel(batch.type)} · {batch.priority_label} priority · elapsed{' '}
              {formatDurationMs(Math.max(0, elapsedMs))}
            </p>
          </div>

          <div className="flex flex-wrap items-center gap-2.5">
            {hasRemaining && (
              <button
                type="button"
                disabled={cancelMut.isPending}
                onClick={() => cancelMut.mutate()}
                className="inline-flex items-center gap-1.5 rounded-full border border-[var(--ef-danger)] px-4 py-2 text-xs font-medium text-[var(--ef-danger)] hover:bg-[var(--ef-danger-soft)]"
              >
                <Ban className="h-3.5 w-3.5" />
                Cancel remaining
              </button>
            )}
            {failedTotal > 0 && (
              <button
                type="button"
                disabled={retryMut.isPending}
                onClick={() => retryMut.mutate()}
                className="inline-flex items-center gap-1.5 rounded-full bg-[var(--ef-accent)] px-4 py-2 text-xs font-medium text-white hover:bg-[var(--ef-accent-hover)]"
              >
                <RotateCcw className="h-3.5 w-3.5" />
                Retry failed ({failedTotal})
              </button>
            )}
            {p.succeeded > 0 && (
              <a
                href={batchDownloadZipUrl(batch.id)}
                className="inline-flex items-center gap-1.5 rounded-full bg-[var(--ef-sage)] px-4 py-2 text-xs font-medium text-white hover:opacity-95"
              >
                <Download className="h-3.5 w-3.5" />
                Download ZIP ({p.succeeded})
              </a>
            )}
          </div>
        </div>
      </div>

      {/* Flowing Progress Strip */}
      <section className="space-y-4 rounded-2xl border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] p-6">
        <div className="flex items-baseline justify-between">
          <span className="font-mono text-xs uppercase tracking-[0.1em] text-[var(--ef-muted)]">
            Aggregated Progress ({Math.round(p.percent_complete)}%)
          </span>
          <span className="font-mono text-xs uppercase text-[var(--ef-ink)]">
            {batch.status.replace('_', ' ')}
          </span>
        </div>

        <div className="flex h-2.5 w-full overflow-hidden rounded-full bg-[var(--ef-surface)]">
          {p.total > 0 && (
            <>
              <div
                style={{ width: `${(p.succeeded / p.total) * 100}%`, backgroundColor: 'var(--ef-sage)' }}
                className="h-full transition-all duration-300"
              />
              <div
                style={{ width: `${(p.running / p.total) * 100}%`, backgroundColor: 'var(--ef-accent)' }}
                className="h-full transition-all duration-300"
              />
              <div
                style={{ width: `${(p.retrying / p.total) * 100}%`, backgroundColor: 'var(--ef-amber)' }}
                className="h-full transition-all duration-300"
              />
              <div
                style={{ width: `${(failedTotal / p.total) * 100}%`, backgroundColor: 'var(--ef-danger)' }}
                className="h-full transition-all duration-300"
              />
            </>
          )}
        </div>

        <div className="grid grid-cols-2 gap-4 pt-2 sm:grid-cols-5">
          <div>
            <span className="font-mono text-[11px] uppercase text-[var(--ef-muted)]">Succeeded</span>
            <p className="font-editorial text-3xl text-[var(--ef-sage)]">{p.succeeded}</p>
          </div>
          <div>
            <span className="font-mono text-[11px] uppercase text-[var(--ef-muted)]">Running</span>
            <p className="font-editorial text-3xl text-[var(--ef-accent)]">{p.running}</p>
          </div>
          <div>
            <span className="font-mono text-[11px] uppercase text-[var(--ef-muted)]">Waiting</span>
            <p className="font-editorial text-3xl text-[var(--ef-ink)]">{p.waiting}</p>
          </div>
          <div>
            <span className="font-mono text-[11px] uppercase text-[var(--ef-muted)]">Retrying</span>
            <p className="font-editorial text-3xl text-[var(--ef-amber)]">{p.retrying}</p>
          </div>
          <div>
            <span className="font-mono text-[11px] uppercase text-[var(--ef-muted)]">Failed / DLQ</span>
            <p className="font-editorial text-3xl text-[var(--ef-danger)]">{failedTotal}</p>
          </div>
        </div>
      </section>

      {/* Child Jobs Table */}
      <section className="space-y-3">
        <h2 className="font-editorial text-2xl text-[var(--ef-ink)]">
          Batch items ({batch.jobs?.length ?? 0})
        </h2>
        <div className="overflow-x-auto">
          <table className="w-full border-collapse text-left">
            <thead>
              <tr className="border-b border-[var(--ef-border)] font-mono text-[11px] uppercase tracking-[0.08em] text-[var(--ef-muted)]">
                <th className="py-3 pr-4 font-normal">Status</th>
                <th className="py-3 pr-4 font-normal">Input File</th>
                <th className="py-3 pr-4 font-normal">Job ID</th>
                <th className="py-3 pr-4 font-normal">Attempts</th>
                <th className="py-3 pr-4 font-normal">Duration</th>
                <th className="py-3 text-right font-normal">Actions</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-[var(--ef-border)] text-sm">
              {(batch.jobs ?? []).map((j) => (
                <tr key={j.id} className="hover:bg-[var(--ef-surface)]/50">
                  <td className="py-3 pr-4">
                    <StatusPill status={j.status} />
                  </td>
                  <td className="py-3 pr-4 font-medium text-[var(--ef-ink)]">
                    {j.input_artifact?.original_filename || '—'}
                  </td>
                  <td className="py-3 pr-4 font-mono text-xs text-[var(--ef-muted)]">
                    #{shortId(j.id)}
                  </td>
                  <td className="py-3 pr-4 font-mono text-xs text-[var(--ef-muted)]">
                    {j.attempt_count}/{j.max_attempts}
                  </td>
                  <td className="py-3 pr-4 font-mono text-xs text-[var(--ef-muted)]">
                    {formatDurationMs(j.execution_ms)}
                  </td>
                  <td className="py-3 text-right">
                    <div className="inline-flex items-center gap-3">
                      {j.output_artifact_id && (
                        <a
                          href={artifactDownloadUrl(j.output_artifact_id)}
                          className="font-mono text-xs text-[var(--ef-sage)] hover:underline"
                        >
                          Download
                        </a>
                      )}
                      <Link
                        to={`/jobs/${j.id}`}
                        className="inline-flex items-center gap-1 font-mono text-xs text-[var(--ef-accent)] hover:underline"
                      >
                        Inspect <ArrowRight className="h-3 w-3" />
                      </Link>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>
    </div>
  );
}
