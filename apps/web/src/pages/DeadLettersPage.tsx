import { useState } from 'react';
import { Link } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowUpRight, RotateCcw, ShieldAlert } from 'lucide-react';
import { listDeadLetters, replayDeadLetter, replayDeadLetterBatch } from '../lib/api';
import { formatRelativeTime, jobTypeLabel, shortId } from '../lib/format';

const FAILURE_CLASSES = ['', 'transient', 'permanent', 'validation', 'timeout', 'worker_loss'];

export function DeadLettersPage() {
  const queryClient = useQueryClient();
  const [failureClass, setFailureClass] = useState('');
  const [jobType, setJobType] = useState('');
  const [onlyUnreplayed, setOnlyUnreplayed] = useState(false);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [banner, setBanner] = useState<string | null>(null);

  const dlqQuery = useQuery({
    queryKey: ['dead-letters', { failureClass, jobType, onlyUnreplayed }],
    queryFn: () =>
      listDeadLetters({
        failure_class: failureClass || undefined,
        job_type: jobType || undefined,
        only_unreplayed: onlyUnreplayed,
        limit: 50,
      }),
    refetchInterval: 5000,
  });

  const replayOne = useMutation({
    mutationFn: (id: string) => replayDeadLetter(id),
    onSuccess: (newJob) => {
      setBanner(`Replayed as new job #${shortId(newJob.id)}.`);
      void queryClient.invalidateQueries({ queryKey: ['dead-letters'] });
    },
    onError: (err) => setBanner(err instanceof Error ? err.message : 'Replay failed'),
  });

  const replaySelected = useMutation({
    mutationFn: (ids: string[]) => replayDeadLetterBatch(ids),
    onSuccess: (res) => {
      const ok = res.results.filter((r) => r.job).length;
      setBanner(`Replayed ${ok} of ${res.results.length} selected dead-letter records.`);
      setSelected(new Set());
      void queryClient.invalidateQueries({ queryKey: ['dead-letters'] });
    },
  });

  const items = dlqQuery.data?.items ?? [];

  const toggleSelect = (id: string) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  return (
    <div className="space-y-8">
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <span className="font-mono text-xs uppercase tracking-[0.12em] text-[var(--ef-muted)]">
            Failure Ledger · Authoritative PostgreSQL DLQ
          </span>
          <h1 className="text-display-lg mt-1 text-[var(--ef-ink)]">
            Dead <span className="italic">letters.</span>
          </h1>
        </div>
        {selected.size > 0 && (
          <button
            type="button"
            disabled={replaySelected.isPending}
            onClick={() => replaySelected.mutate(Array.from(selected))}
            className="inline-flex items-center gap-2 rounded-full bg-[var(--ef-accent)] px-5 py-2 text-xs font-medium text-white hover:bg-[var(--ef-accent-hover)]"
          >
            <RotateCcw className="h-3.5 w-3.5" />
            Replay selected ({selected.size})
          </button>
        )}
      </header>

      {banner && (
        <div className="rounded-xl border border-[var(--ef-border-strong)] bg-[var(--ef-surface-elevated)] px-4 py-3 text-xs text-[var(--ef-ink)]">
          {banner}
        </div>
      )}

      {/* Filters */}
      <section className="flex flex-wrap items-center justify-between gap-4 border-y border-[var(--ef-border)] py-4">
        <div className="flex flex-wrap items-center gap-1.5">
          {FAILURE_CLASSES.map((cls) => (
            <button
              key={cls || 'all'}
              type="button"
              onClick={() => setFailureClass(cls)}
              className={`rounded-full px-3 py-1 font-mono text-[11px] uppercase ${
                failureClass === cls
                  ? 'bg-[var(--ef-ink)] text-[var(--ef-bg)]'
                  : 'text-[var(--ef-muted)] hover:bg-[var(--ef-surface)]'
              }`}
            >
              {cls || 'all classes'}
            </button>
          ))}
        </div>

        <div className="flex items-center gap-3">
          <select
            aria-label="Filter dead letters by operation"
            value={jobType}
            onChange={(e) => setJobType(e.target.value)}
            className="rounded-full border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] px-3 py-1.5 text-xs text-[var(--ef-ink)]"
          >
            <option value="">All operations</option>
            <option value="image.resize">Image Resize</option>
            <option value="image.convert">Image Conversion</option>
            <option value="image.compress">Image Compress</option>
            <option value="file.checksum">File Checksum</option>
            <option value="csv.analyze">CSV Analyze</option>
            <option value="archive.zip">Archive ZIP</option>
          </select>

          <label className="inline-flex items-center gap-2 text-xs text-[var(--ef-muted)]">
            <input
              type="checkbox"
              checked={onlyUnreplayed}
              onChange={(e) => setOnlyUnreplayed(e.target.checked)}
              className="accent-[var(--ef-accent)]"
            />
            Unreplayed only
          </label>
        </div>
      </section>

      {items.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-[var(--ef-border-strong)] py-16 text-center">
          <ShieldAlert className="mx-auto h-7 w-7 text-[var(--ef-sage)]" />
          <p className="mt-3 font-editorial text-2xl text-[var(--ef-ink)]">
            No dead-lettered jobs.
          </p>
          <p className="mt-1 text-sm text-[var(--ef-muted)]">
            Exhausted retries and non-retryable failures appear here for safe inspection and replay.
          </p>
        </div>
      ) : (
        <div className="divide-y divide-[var(--ef-border)] border-y border-[var(--ef-border)]">
          {items.map((dl) => (
            <div
              key={dl.id}
              className="grid grid-cols-1 gap-4 py-4 sm:grid-cols-12 sm:items-center"
            >
              <div className="flex items-start gap-3 sm:col-span-5">
                <input
                  type="checkbox"
                  checked={selected.has(dl.id)}
                  onChange={() => toggleSelect(dl.id)}
                  aria-label={`Select dead letter ${shortId(dl.job_id)}`}
                  className="mt-1 accent-[var(--ef-accent)]"
                />
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-sm font-medium text-[var(--ef-ink)]">
                      {jobTypeLabel(dl.job_type)}
                    </span>
                    <span className="rounded-full bg-[var(--ef-danger-soft)] px-2 py-0.5 font-mono text-[10px] uppercase text-[var(--ef-danger)]">
                      {dl.failure_class}
                    </span>
                  </div>
                  <p className="mt-1 text-xs text-[var(--ef-ink-secondary)]">
                    <span className="font-mono text-[var(--ef-danger)]">{dl.error_code}:</span>{' '}
                    {dl.error_message || 'Execution failed'}
                  </p>
                </div>
              </div>

              <div className="font-mono text-xs text-[var(--ef-muted)] sm:col-span-3">
                <Link to={`/jobs/${dl.job_id}`} className="hover:underline">
                  job #{shortId(dl.job_id)}
                </Link>
                <div>
                  {dl.attempt_count} attempt{dl.attempt_count === 1 ? '' : 's'} ·{' '}
                  {formatRelativeTime(dl.dead_lettered_at)}
                </div>
              </div>

              <div className="flex items-center justify-end gap-3 sm:col-span-4">
                {dl.replayed_job_id ? (
                  <Link
                    to={`/jobs/${dl.replayed_job_id}`}
                    className="inline-flex items-center gap-1 rounded-full bg-[var(--ef-sage-soft)] px-3 py-1 font-mono text-xs text-[var(--ef-sage)]"
                  >
                    Replayed #{shortId(dl.replayed_job_id)}
                    <ArrowUpRight className="h-3 w-3" />
                  </Link>
                ) : (
                  <button
                    type="button"
                    disabled={replayOne.isPending}
                    onClick={() => replayOne.mutate(dl.id)}
                    className="inline-flex items-center gap-1.5 rounded-full border border-[var(--ef-accent)] px-3.5 py-1.5 text-xs font-medium text-[var(--ef-accent)] hover:bg-[var(--ef-accent)] hover:text-white"
                  >
                    <RotateCcw className="h-3 w-3" />
                    Replay as new job
                  </button>
                )}
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
