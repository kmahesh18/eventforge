import { useState } from 'react';
import { Link } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { ArrowRight, ChevronLeft, ChevronRight, Plus, Search } from 'lucide-react';
import { listJobs } from '../lib/api';
import { formatDurationMs, formatRelativeTime, jobTypeLabel, shortId } from '../lib/format';
import { StatusPill } from '../components/StatusPill';

const STATUS_OPTIONS = [
  '',
  'pending',
  'queued',
  'running',
  'retry_wait',
  'succeeded',
  'failed',
  'dead_lettered',
  'cancelled',
];
const TYPE_OPTIONS = [
  '',
  'image.resize',
  'image.convert',
  'image.compress',
  'file.checksum',
  'csv.analyze',
  'archive.zip',
];
const PAGE_SIZE = 15;

export function JobsPage() {
  const [status, setStatus] = useState('');
  const [jobType, setJobType] = useState('');
  const [search, setSearch] = useState('');
  const [sort, setSort] = useState('created_at');
  const [order, setOrder] = useState<'desc' | 'asc'>('desc');
  const [page, setPage] = useState(0);

  const jobsQuery = useQuery({
    queryKey: ['jobs', { status, type: jobType, q: search, sort, order, page }],
    queryFn: () =>
      listJobs({
        status: status || undefined,
        type: jobType || undefined,
        q: search.trim() || undefined,
        sort,
        order,
        limit: PAGE_SIZE,
        offset: page * PAGE_SIZE,
      }),
    refetchInterval: 5000,
  });

  const data = jobsQuery.data;
  const items = data?.items ?? [];
  const total = data?.total ?? 0;
  const totalPages = Math.max(1, Math.ceil(total / PAGE_SIZE));

  return (
    <div className="space-y-8">
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <span className="font-mono text-xs uppercase tracking-[0.12em] text-[var(--ef-muted)]">
            Execution Ledger
          </span>
          <h1 className="text-display-lg mt-1 text-[var(--ef-ink)]">
            Job <span className="italic">history.</span>
          </h1>
        </div>
        <Link
          to="/playground"
          className="inline-flex items-center gap-2 rounded-full bg-[var(--ef-ink)] px-5 py-2 text-sm font-medium text-[var(--ef-bg)] hover:opacity-90"
        >
          <Plus className="h-4 w-4" />
          New job
        </Link>
      </header>

      {/* Filters & Search */}
      <section className="space-y-4 border-y border-[var(--ef-border)] py-4">
        <div className="flex flex-wrap items-center gap-3">
          <div className="relative flex-1 min-w-[220px]">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-[var(--ef-muted)]" />
            <input
              type="search"
              value={search}
              onChange={(e) => {
                setSearch(e.target.value);
                setPage(0);
              }}
              placeholder="Search by job UUID, type, worker, or error..."
              className="w-full rounded-full border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] py-2 pl-9 pr-4 text-sm text-[var(--ef-ink)] placeholder:text-[var(--ef-muted)]"
            />
          </div>

          <select
            aria-label="Filter by job type"
            value={jobType}
            onChange={(e) => {
              setJobType(e.target.value);
              setPage(0);
            }}
            className="rounded-full border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] px-3.5 py-2 text-xs text-[var(--ef-ink)]"
          >
            {TYPE_OPTIONS.map((t) => (
              <option key={t || 'all'} value={t}>
                {t ? jobTypeLabel(t) : 'All operations'}
              </option>
            ))}
          </select>

          <select
            aria-label="Sort jobs"
            value={`${sort}:${order}`}
            onChange={(e) => {
              const [s, o] = e.target.value.split(':');
              setSort(s);
              setOrder(o as 'asc' | 'desc');
              setPage(0);
            }}
            className="rounded-full border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] px-3.5 py-2 text-xs text-[var(--ef-ink)]"
          >
            <option value="created_at:desc">Newest first</option>
            <option value="created_at:asc">Oldest first</option>
            <option value="updated_at:desc">Recently updated</option>
            <option value="status:asc">Status (A–Z)</option>
          </select>
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          {STATUS_OPTIONS.map((s) => (
            <button
              key={s || 'all'}
              type="button"
              onClick={() => {
                setStatus(s);
                setPage(0);
              }}
              className={`rounded-full px-3 py-1 font-mono text-[11px] uppercase tracking-[0.06em] transition-colors ${
                status === s
                  ? 'bg-[var(--ef-ink)] text-[var(--ef-bg)]'
                  : 'text-[var(--ef-muted)] hover:bg-[var(--ef-surface)] hover:text-[var(--ef-ink)]'
              }`}
            >
              {s || 'all'}
            </button>
          ))}
        </div>
      </section>

      {/* Editorial Table */}
      {jobsQuery.isLoading ? (
        <div className="py-12 text-center font-mono text-xs text-[var(--ef-muted)]">
          Loading job history...
        </div>
      ) : jobsQuery.isError ? (
        <div
          role="alert"
          className="rounded-xl border border-[var(--ef-danger)] bg-[var(--ef-danger-soft)] p-4 text-sm text-[var(--ef-danger)]"
        >
          Unable to load jobs. Ensure the EventForge API is running.
        </div>
      ) : items.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-[var(--ef-border-strong)] py-16 text-center">
          <p className="font-editorial text-2xl text-[var(--ef-ink)]">No matching jobs found.</p>
          <p className="mt-1 text-sm text-[var(--ef-muted)]">
            {status || jobType || search
              ? 'Try clearing your active filters or search query.'
              : 'Submit your first job from the Playground to populate the ledger.'}
          </p>
        </div>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full border-collapse text-left">
            <thead>
              <tr className="border-b border-[var(--ef-border)] font-mono text-[11px] uppercase tracking-[0.08em] text-[var(--ef-muted)]">
                <th className="py-3 pr-4 font-normal">Status</th>
                <th className="py-3 pr-4 font-normal">Operation</th>
                <th className="py-3 pr-4 font-normal">Job ID</th>
                <th className="py-3 pr-4 font-normal">Worker</th>
                <th className="py-3 pr-4 font-normal">Duration</th>
                <th className="py-3 pr-4 font-normal">Submitted</th>
                <th className="py-3 text-right font-normal" />
              </tr>
            </thead>
            <tbody className="divide-y divide-[var(--ef-border)] text-sm">
              {items.map((job) => (
                <tr
                  key={job.id}
                  className="transition-colors hover:bg-[var(--ef-surface)]/55"
                >
                  <td className="py-3.5 pr-4">
                    <StatusPill status={job.status} />
                  </td>
                  <td className="py-3.5 pr-4 font-medium text-[var(--ef-ink)]">
                    <Link to={`/jobs/${job.id}`} className="hover:underline">
                      {jobTypeLabel(job.type)}
                    </Link>
                  </td>
                  <td className="py-3.5 pr-4 font-mono text-xs text-[var(--ef-muted)]">
                    #{shortId(job.id)}
                  </td>
                  <td className="py-3.5 pr-4 font-mono text-xs text-[var(--ef-muted)]">
                    {job.assigned_worker || '—'}
                  </td>
                  <td className="py-3.5 pr-4 font-mono text-xs text-[var(--ef-muted)]">
                    {formatDurationMs(job.execution_ms)}
                  </td>
                  <td className="py-3.5 pr-4 font-mono text-xs text-[var(--ef-muted)]">
                    {formatRelativeTime(job.created_at)}
                  </td>
                  <td className="py-3.5 text-right">
                    <Link
                      to={`/jobs/${job.id}`}
                      className="inline-flex items-center gap-1 font-mono text-xs text-[var(--ef-accent)] hover:underline"
                    >
                      Inspect
                      <ArrowRight className="h-3.5 w-3.5" />
                    </Link>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {/* Pagination */}
      {total > 0 && (
        <div className="flex items-center justify-between border-t border-[var(--ef-border)] pt-4 text-xs text-[var(--ef-muted)]">
          <span className="font-mono">
            Showing {page * PAGE_SIZE + 1}–{Math.min((page + 1) * PAGE_SIZE, total)} of {total}
          </span>
          <div className="flex items-center gap-2">
            <button
              type="button"
              disabled={page === 0}
              onClick={() => setPage((p) => Math.max(0, p - 1))}
              className="inline-flex items-center gap-1 rounded-full border border-[var(--ef-border)] px-3 py-1.5 disabled:opacity-40"
            >
              <ChevronLeft className="h-3.5 w-3.5" />
              Prev
            </button>
            <span className="font-mono">
              {page + 1} / {totalPages}
            </span>
            <button
              type="button"
              disabled={page + 1 >= totalPages}
              onClick={() => setPage((p) => p + 1)}
              className="inline-flex items-center gap-1 rounded-full border border-[var(--ef-border)] px-3 py-1.5 disabled:opacity-40"
            >
              Next
              <ChevronRight className="h-3.5 w-3.5" />
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
