import { useQuery } from '@tanstack/react-query';
import { Cpu, RefreshCw } from 'lucide-react';
import { listWorkers } from '../lib/api';
import { formatBytes, formatRelativeTime, formatUptime } from '../lib/format';

export function WorkersPage() {
  const workersQuery = useQuery({
    queryKey: ['workers'],
    queryFn: listWorkers,
    refetchInterval: 3000,
  });

  const workers = workersQuery.data ?? [];
  const onlineCount = workers.filter((w) => w.online).length;
  const goCount = workers.filter((w) => w.online && w.runtime === 'go').length;
  const rustCount = workers.filter((w) => w.online && w.runtime === 'rust').length;

  return (
    <div className="space-y-10">
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <span className="font-mono text-xs uppercase tracking-[0.12em] text-[var(--ef-muted)]">
            Polyglot Worker Fleet
          </span>
          <h1 className="text-display-lg mt-1 text-[var(--ef-ink)]">
            Registered <span className="italic">workers.</span>
          </h1>
        </div>
        <div className="flex flex-wrap items-center gap-3">
          <span className="font-mono text-xs text-[var(--ef-muted)]">
            {onlineCount} online ({goCount} Go · {rustCount} Rust) · {workers.length} total
          </span>
          <button
            type="button"
            onClick={() => void workersQuery.refetch()}
            className="inline-flex items-center gap-1.5 rounded-full border border-[var(--ef-border)] px-3.5 py-1.5 text-xs text-[var(--ef-muted)] hover:text-[var(--ef-ink)]"
          >
            <RefreshCw className="h-3.5 w-3.5" />
            Refresh
          </button>
        </div>
      </header>

      {workers.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-[var(--ef-border-strong)] py-16 text-center">
          <Cpu className="mx-auto h-7 w-7 text-[var(--ef-muted)]" />
          <p className="mt-3 font-editorial text-2xl text-[var(--ef-ink)]">
            No workers registered yet.
          </p>
          <p className="mt-1 text-sm text-[var(--ef-muted)]">
            Start a Go or Rust worker process to begin claiming jobs from RabbitMQ.
          </p>
        </div>
      ) : (
        <div className="divide-y divide-[var(--ef-border)] border-y border-[var(--ef-border)]">
          {workers.map((w) => {
            const isRust = w.runtime === 'rust';
            return (
              <div
                key={w.id}
                className="grid grid-cols-1 gap-4 py-5 sm:grid-cols-12 sm:items-center"
              >
                <div className="space-y-1 sm:col-span-4">
                  <div className="flex flex-wrap items-center gap-2">
                    <span
                      className="h-2 w-2 rounded-full"
                      style={{
                        backgroundColor: w.online ? 'var(--ef-sage)' : 'var(--ef-muted)',
                      }}
                    />
                    <span className="font-mono text-sm font-medium text-[var(--ef-ink)]">
                      {w.id}
                    </span>
                    <span
                      className="rounded-full px-2 py-0.5 font-mono text-[10px] font-medium uppercase"
                      style={{
                        backgroundColor: isRust
                          ? 'color-mix(in srgb, var(--ef-accent) 14%, transparent)'
                          : 'color-mix(in srgb, var(--ef-sage) 16%, transparent)',
                        color: isRust ? 'var(--ef-accent)' : 'var(--ef-sage)',
                      }}
                    >
                      {w.runtime || 'go'} v{w.version || '0.3.0'}
                    </span>
                  </div>
                  <p className="font-mono text-xs text-[var(--ef-muted)]">
                    host: {w.hostname} · status: {w.online ? w.status : 'offline'}
                    {w.memory_rss_bytes ? ` · mem: ${formatBytes(w.memory_rss_bytes)}` : ''}
                  </p>
                </div>

                <div className="sm:col-span-4">
                  <span className="font-mono text-[11px] uppercase tracking-[0.08em] text-[var(--ef-muted)]">
                    Active / Slots &amp; Capabilities
                  </span>
                  <p className="mt-0.5 font-mono text-sm text-[var(--ef-ink)]">
                    {w.current_jobs} / {w.concurrency}
                  </p>
                  <div className="mt-1.5 flex flex-wrap gap-1.5">
                    {w.supported_types.map((t) => (
                      <span
                        key={t}
                        className="rounded bg-[var(--ef-surface)] px-1.5 py-0.5 font-mono text-[10px] text-[var(--ef-muted)]"
                      >
                        {t}
                      </span>
                    ))}
                  </div>
                </div>

                <div className="sm:col-span-2">
                  <span className="font-mono text-[11px] uppercase tracking-[0.08em] text-[var(--ef-muted)]">
                    Completed
                  </span>
                  <p className="mt-0.5 font-mono text-sm text-[var(--ef-ink)]">
                    {w.jobs_completed} ok · {w.jobs_failed} err
                  </p>
                </div>

                <div className="sm:col-span-2 sm:text-right">
                  <span className="font-mono text-[11px] uppercase tracking-[0.08em] text-[var(--ef-muted)]">
                    Heartbeat
                  </span>
                  <p className="mt-0.5 font-mono text-xs text-[var(--ef-ink)]">
                    {formatRelativeTime(w.last_heartbeat_at)}
                  </p>
                  <p className="font-mono text-[11px] text-[var(--ef-muted)]">
                    uptime {formatUptime(w.uptime_seconds)}
                  </p>
                </div>
              </div>
            );
          })}
        </div>
      )}

      <section className="rounded-2xl border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] p-5">
        <span className="font-mono text-xs uppercase tracking-[0.1em] text-[var(--ef-muted)]">
          Polyglot Horizontal Scaling
        </span>
        <p className="mt-1.5 text-sm text-[var(--ef-ink-secondary)]">
          Add another Go or Rust worker process and watch it register with its capabilities within
          seconds:
        </p>
        <pre className="mt-3 overflow-x-auto rounded-lg bg-[var(--ef-surface)] p-3.5 font-mono text-xs text-[var(--ef-ink)]">
          {`# Add a Go worker
WORKER_ID=go-worker-2 WORKER_CONCURRENCY=4 go run ./backend/cmd/worker

# Add a Rust worker (release build)
WORKER_ID=rust-worker-2 WORKER_CONCURRENCY=4 ./workers/rust/target/release/eventforge-rust-worker`}
        </pre>
      </section>
    </div>
  );
}
