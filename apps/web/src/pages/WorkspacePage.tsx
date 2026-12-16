import { Link } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { ArrowRight, Plus, RefreshCw } from 'lucide-react';
import { getQueues, getStatistics, listJobs, listWorkers } from '../lib/api';
import { formatDurationMs, formatRelativeTime, jobTypeLabel, shortId } from '../lib/format';
import { LivePipelineDiagram } from '../components/PipelineCanvas';
import { StatusPill } from '../components/StatusPill';

export function WorkspacePage() {
  const statsQuery = useQuery({
    queryKey: ['statistics'],
    queryFn: getStatistics,
    refetchInterval: 4000,
  });

  const queuesQuery = useQuery({
    queryKey: ['queues'],
    queryFn: getQueues,
    refetchInterval: 4000,
  });

  const recentJobsQuery = useQuery({
    queryKey: ['jobs', { limit: 8, offset: 0 }],
    queryFn: () => listJobs({ limit: 8, offset: 0 }),
    refetchInterval: 4000,
  });

  const workersQuery = useQuery({
    queryKey: ['workers'],
    queryFn: listWorkers,
    refetchInterval: 5000,
  });

  const stats = statsQuery.data;
  const primaryQueue = queuesQuery.data?.[0];
  const recentJobs = recentJobsQuery.data?.items ?? [];
  const workers = workersQuery.data ?? [];

  const handleRefreshAll = () => {
    void statsQuery.refetch();
    void queuesQuery.refetch();
    void recentJobsQuery.refetch();
    void workersQuery.refetch();
  };

  return (
    <div className="space-y-12">
      {/* Header */}
      <section className="flex flex-wrap items-end justify-between gap-6">
        <div>
          <span className="font-mono text-xs uppercase tracking-[0.12em] text-[var(--ef-muted)]">
            Operations Overview
          </span>
          <h1 className="text-display-lg mt-1 text-[var(--ef-ink)]">
            Calm control over <span className="italic">live work.</span>
          </h1>
        </div>
        <div className="flex items-center gap-3">
          <button
            type="button"
            onClick={handleRefreshAll}
            className="inline-flex items-center gap-1.5 rounded-full border border-[var(--ef-border)] px-3.5 py-2 text-xs font-medium text-[var(--ef-muted)] transition-colors hover:border-[var(--ef-border-strong)] hover:text-[var(--ef-ink)]"
          >
            <RefreshCw className="h-3.5 w-3.5" />
            Refresh
          </button>
          <Link
            to="/playground"
            className="inline-flex items-center gap-2 rounded-full bg-[var(--ef-accent)] px-5 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--ef-accent-hover)]"
          >
            <Plus className="h-4 w-4" />
            Create job
          </Link>
        </div>
      </section>

      {/* Inline Typographic Metrics — No repetitive KPI cards */}
      <section
        aria-label="Key system metrics"
        className="grid grid-cols-2 gap-x-8 gap-y-6 border-y border-[var(--ef-border)] py-6 sm:grid-cols-4"
      >
        <div>
          <span className="font-mono text-[11px] uppercase tracking-[0.1em] text-[var(--ef-muted)]">
            Total Jobs
          </span>
          <p className="mt-1 font-editorial text-4xl text-[var(--ef-ink)]">
            {stats?.total_jobs ?? 0}
          </p>
          <p className="mt-0.5 font-mono text-xs text-[var(--ef-sage)]">
            {stats?.succeeded_jobs ?? 0} succeeded
          </p>
        </div>

        <div>
          <span className="font-mono text-[11px] uppercase tracking-[0.1em] text-[var(--ef-muted)]">
            In Flight
          </span>
          <p className="mt-1 font-editorial text-4xl text-[var(--ef-ink)]">
            {(stats?.running_jobs ?? 0) + (stats?.queued_jobs ?? 0) + (stats?.pending_jobs ?? 0)}
          </p>
          <p className="mt-0.5 font-mono text-xs text-[var(--ef-muted)]">
            {stats?.running_jobs ?? 0} running · {primaryQueue?.messages_ready ?? 0} queued
          </p>
        </div>

        <div>
          <span className="font-mono text-[11px] uppercase tracking-[0.1em] text-[var(--ef-muted)]">
            Active Workers
          </span>
          <p className="mt-1 font-editorial text-4xl text-[var(--ef-ink)]">
            {stats?.online_workers ?? 0}
            <span className="text-xl text-[var(--ef-muted)]">/{stats?.total_workers ?? 0}</span>
          </p>
          <p className="mt-0.5 font-mono text-xs text-[var(--ef-muted)]">
            {workers.reduce((acc, w) => acc + (w.online ? w.concurrency : 0), 0)} concurrency slots
          </p>
        </div>

        <div>
          <span className="font-mono text-[11px] uppercase tracking-[0.1em] text-[var(--ef-muted)]">
            Avg Execution
          </span>
          <p className="mt-1 font-editorial text-4xl text-[var(--ef-ink)]">
            {stats && stats.succeeded_jobs > 0 ? formatDurationMs(stats.avg_exec_ms) : '—'}
          </p>
          <p className="mt-0.5 font-mono text-xs text-[var(--ef-muted)]">
            queue wait {stats && stats.total_jobs > 0 ? formatDurationMs(Math.max(0, stats.avg_queue_wait_ms)) : '—'}
          </p>
        </div>
      </section>

      {/* Live Queue Visualization */}
      <LivePipelineDiagram stats={stats} queue={primaryQueue} />

      {/* Recent Executions */}
      <section className="space-y-4">
        <div className="flex items-baseline justify-between">
          <h2 className="font-editorial text-3xl text-[var(--ef-ink)]">Recent executions</h2>
          <Link
            to="/jobs"
            className="inline-flex items-center gap-1 text-xs font-medium text-[var(--ef-muted)] hover:text-[var(--ef-ink)]"
          >
            View all jobs
            <ArrowRight className="h-3.5 w-3.5" />
          </Link>
        </div>

        {recentJobs.length === 0 ? (
          <div className="rounded-2xl border border-dashed border-[var(--ef-border-strong)] py-14 text-center">
            <p className="font-editorial text-2xl text-[var(--ef-ink)]">
              The queue is quiet.
            </p>
            <p className="mt-1 text-sm text-[var(--ef-muted)]">
              Upload an image or file in the Playground to watch a job flow through the system.
            </p>
            <Link
              to="/playground"
              className="mt-5 inline-flex items-center gap-2 rounded-full bg-[var(--ef-ink)] px-5 py-2 text-xs font-medium text-[var(--ef-bg)]"
            >
              Open Playground
              <ArrowRight className="h-3.5 w-3.5" />
            </Link>
          </div>
        ) : (
          <div className="divide-y divide-[var(--ef-border)] border-y border-[var(--ef-border)]">
            {recentJobs.map((job) => (
              <Link
                key={job.id}
                to={`/jobs/${job.id}`}
                className="grid grid-cols-1 items-center gap-2 py-3.5 transition-colors hover:bg-[var(--ef-surface)]/60 sm:grid-cols-12 sm:px-2"
              >
                <div className="flex items-center gap-3 sm:col-span-4">
                  <StatusPill status={job.status} />
                  <span className="font-medium text-sm text-[var(--ef-ink)]">
                    {jobTypeLabel(job.type)}
                  </span>
                </div>
                <div className="font-mono text-xs text-[var(--ef-muted)] sm:col-span-3">
                  #{shortId(job.id)}
                </div>
                <div className="font-mono text-xs text-[var(--ef-muted)] sm:col-span-3">
                  {job.assigned_worker || 'unassigned'}
                </div>
                <div className="flex items-center justify-between gap-2 font-mono text-xs text-[var(--ef-muted)] sm:col-span-2 sm:justify-end">
                  <span>
                    {job.execution_ms != null
                      ? formatDurationMs(job.execution_ms)
                      : formatRelativeTime(job.created_at)}
                  </span>
                  <ArrowRight className="h-3.5 w-3.5" />
                </div>
              </Link>
            ))}
          </div>
        )}
      </section>
    </div>
  );
}
