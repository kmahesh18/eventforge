import { useMemo, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { motion } from 'motion/react';
import { Activity, CheckCircle2, ChevronDown, ChevronUp, Download, Play, Zap } from 'lucide-react';
import { listBenchmarks, listWorkers, runBenchmark } from '../lib/api';
import { formatDurationMs, formatRelativeTime } from '../lib/format';
import type { BenchmarkRun } from '../lib/types';

const BENCH_OPS = [
  {
    type: 'image.resize',
    label: 'Image Resize (640px)',
    detail: 'Decode 960×640 PNG → Catmull-Rom resize → encode',
    payload: { width: 640, preserve_aspect_ratio: true },
  },
  {
    type: 'image.compress',
    label: 'Image Compress (q=72)',
    detail: 'Decode → alpha matte → JPEG encode at quality 72',
    payload: { quality: 72 },
  },
  {
    type: 'file.checksum',
    label: 'SHA-256 Checksum',
    detail: 'Streamed 64 KB buffer SHA-256 digest verification',
    payload: { algorithm: 'sha256' },
  },
];

export function PerfLabPage() {
  const queryClient = useQueryClient();
  const [selectedOp, setSelectedOp] = useState(BENCH_OPS[0].type);
  const [jobCount, setJobCount] = useState(30);
  const [methodologyOpen, setMethodologyOpen] = useState(false);
  const [runningLabel, setRunningLabel] = useState<string | null>(null);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);

  const benchmarksQuery = useQuery({
    queryKey: ['benchmarks'],
    queryFn: listBenchmarks,
    refetchInterval: 5000,
  });

  const workersQuery = useQuery({
    queryKey: ['workers'],
    queryFn: listWorkers,
    refetchInterval: 4000,
  });

  const runMutation = useMutation({
    mutationFn: runBenchmark,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['benchmarks'] });
    },
  });

  const workers = workersQuery.data ?? [];
  const goOnline = workers.some((w) => w.online && w.runtime === 'go');
  const rustOnline = workers.some((w) => w.online && w.runtime === 'rust');

  const runs = useMemo(() => benchmarksQuery.data ?? [], [benchmarksQuery.data]);

  const { latestGo, latestRust } = useMemo(() => {
    const filtered = runs.filter(
      (r) => r.operation === selectedOp && r.metrics && r.metrics.jobs_succeeded > 0,
    );
    return {
      latestGo: filtered.find((r) => r.runtime === 'go') ?? null,
      latestRust: filtered.find((r) => r.runtime === 'rust') ?? null,
    };
  }, [runs, selectedOp]);

  const currentOpMeta = BENCH_OPS.find((o) => o.type === selectedOp) ?? BENCH_OPS[0];

  const handleRunSingle = async (runtime: 'go' | 'rust') => {
    setErrorMsg(null);
    setRunningLabel(`Running ${jobCount} ${selectedOp} jobs on ${runtime.toUpperCase()}...`);
    try {
      await runMutation.mutateAsync({
        operation: selectedOp,
        runtime,
        job_count: jobCount,
        warmup_count: 5,
        payload: currentOpMeta.payload,
      });
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Benchmark failed');
    } finally {
      setRunningLabel(null);
    }
  };

  const handleRunHeadToHead = async () => {
    setErrorMsg(null);
    try {
      setRunningLabel(`1/2: Running ${jobCount} ${selectedOp} jobs on Go...`);
      await runMutation.mutateAsync({
        operation: selectedOp,
        runtime: 'go',
        job_count: jobCount,
        warmup_count: 5,
        payload: currentOpMeta.payload,
      });
      setRunningLabel(`2/2: Running ${jobCount} ${selectedOp} jobs on Rust...`);
      await runMutation.mutateAsync({
        operation: selectedOp,
        runtime: 'rust',
        job_count: jobCount,
        warmup_count: 5,
        payload: currentOpMeta.payload,
      });
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Head-to-head benchmark failed');
    } finally {
      setRunningLabel(null);
    }
  };

  const handleDownloadReport = () => {
    const blob = new Blob([JSON.stringify({ exported_at: new Date().toISOString(), runs }, null, 2)], {
      type: 'application/json',
    });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `eventforge-perf-lab-${selectedOp}.json`;
    a.click();
    URL.revokeObjectURL(url);
  };

  const maxThroughput = Math.max(
    latestGo?.metrics.complete_jobs_per_s ?? 0,
    latestRust?.metrics.complete_jobs_per_s ?? 0,
    1,
  );
  const maxP95 = Math.max(latestGo?.metrics.exec_p95_ms ?? 0, latestRust?.metrics.exec_p95_ms ?? 0, 1);

  const speedupRatio =
    latestGo && latestRust && latestGo.metrics.complete_jobs_per_s > 0
      ? latestRust.metrics.complete_jobs_per_s / latestGo.metrics.complete_jobs_per_s
      : null;

  return (
    <div className="space-y-12">
      <header className="flex flex-wrap items-end justify-between gap-6 border-b border-[var(--ef-border)] pb-8">
        <div className="max-w-2xl">
          <span className="font-mono text-xs uppercase tracking-[0.14em] text-[var(--ef-muted)]">
            Polyglot Performance Lab
          </span>
          <h1 className="text-display-lg mt-2 text-[var(--ef-ink)]">
            Go vs Rust, <span className="italic">measured live.</span>
          </h1>
          <p className="mt-3 text-sm leading-relaxed text-[var(--ef-ink-secondary)]">
            Dispatch identical workloads through PostgreSQL, RabbitMQ, and live worker pools. Every
            number below is measured directly from real execution records — never simulated.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-3 font-mono text-xs">
          <span className="inline-flex items-center gap-2 rounded-full border border-[var(--ef-border)] px-3 py-1.5">
            <span
              className="h-2 w-2 rounded-full"
              style={{ backgroundColor: goOnline ? 'var(--ef-sage)' : 'var(--ef-muted)' }}
            />
            Go worker {goOnline ? 'online' : 'offline'}
          </span>
          <span className="inline-flex items-center gap-2 rounded-full border border-[var(--ef-border)] px-3 py-1.5">
            <span
              className="h-2 w-2 rounded-full"
              style={{ backgroundColor: rustOnline ? 'var(--ef-accent)' : 'var(--ef-muted)' }}
            />
            Rust worker {rustOnline ? 'online' : 'offline'}
          </span>
        </div>
      </header>

      {/* Interactive Controls */}
      <section className="grid grid-cols-1 gap-8 lg:grid-cols-12">
        <div className="space-y-5 lg:col-span-7">
          <div>
            <span className="font-mono text-[11px] uppercase tracking-[0.12em] text-[var(--ef-muted)]">
              1. Workload
            </span>
            <div className="mt-2.5 flex flex-wrap gap-2">
              {BENCH_OPS.map((op) => {
                const active = op.type === selectedOp;
                return (
                  <button
                    key={op.type}
                    type="button"
                    onClick={() => setSelectedOp(op.type)}
                    className={`rounded-full border px-4 py-2 text-left text-xs transition-colors ${
                      active
                        ? 'border-[var(--ef-ink)] bg-[var(--ef-ink)] text-[var(--ef-bg)]'
                        : 'border-[var(--ef-border)] bg-transparent text-[var(--ef-ink)] hover:border-[var(--ef-border-strong)]'
                    }`}
                  >
                    <span className="font-medium">{op.label}</span>
                  </button>
                );
              })}
            </div>
            <p className="mt-2 font-mono text-xs text-[var(--ef-muted)]">{currentOpMeta.detail}</p>
          </div>

          <div>
            <span className="font-mono text-[11px] uppercase tracking-[0.12em] text-[var(--ef-muted)]">
              2. Sample Size (+5 warm-up jobs, bounded for local 16 GB laptop)
            </span>
            <div className="mt-2.5 flex items-center gap-2">
              {[20, 30, 45, 60].map((n) => (
                <button
                  key={n}
                  type="button"
                  onClick={() => setJobCount(n)}
                  className={`rounded-full border px-3.5 py-1.5 font-mono text-xs transition-colors ${
                    jobCount === n
                      ? 'border-[var(--ef-accent)] bg-[var(--ef-accent)]/10 text-[var(--ef-accent)]'
                      : 'border-[var(--ef-border)] text-[var(--ef-muted)] hover:text-[var(--ef-ink)]'
                  }`}
                >
                  {n} jobs
                </button>
              ))}
            </div>
          </div>
        </div>

        <div className="flex flex-col justify-between gap-4 rounded-2xl border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] p-6 lg:col-span-5">
          <div>
            <span className="font-mono text-[11px] uppercase tracking-[0.12em] text-[var(--ef-muted)]">
              3. Execute Real Benchmark
            </span>
            <p className="mt-1.5 text-sm text-[var(--ef-ink-secondary)]">
              Routes exclusively to the selected runtime lane via RabbitMQ direct routing.
            </p>
          </div>

          <div className="flex flex-wrap gap-2.5">
            <button
              type="button"
              disabled={runningLabel !== null || !goOnline}
              onClick={() => void handleRunSingle('go')}
              className="inline-flex items-center gap-2 rounded-full border border-[var(--ef-sage)] px-4 py-2 text-xs font-medium text-[var(--ef-sage)] transition-colors hover:bg-[var(--ef-sage)] hover:text-white disabled:opacity-40"
            >
              <Play className="h-3.5 w-3.5" />
              Run Go
            </button>
            <button
              type="button"
              disabled={runningLabel !== null || !rustOnline}
              onClick={() => void handleRunSingle('rust')}
              className="inline-flex items-center gap-2 rounded-full border border-[var(--ef-accent)] px-4 py-2 text-xs font-medium text-[var(--ef-accent)] transition-colors hover:bg-[var(--ef-accent)] hover:text-white disabled:opacity-40"
            >
              <Play className="h-3.5 w-3.5" />
              Run Rust
            </button>
            <button
              type="button"
              disabled={runningLabel !== null || !goOnline || !rustOnline}
              onClick={() => void handleRunHeadToHead()}
              className="inline-flex items-center gap-2 rounded-full bg-[var(--ef-ink)] px-4 py-2 text-xs font-medium text-[var(--ef-bg)] transition-opacity hover:opacity-90 disabled:opacity-40"
            >
              <Zap className="h-3.5 w-3.5" />
              Head-to-Head
            </button>
          </div>

          {runningLabel && (
            <div className="flex items-center gap-2 font-mono text-xs text-[var(--ef-accent)]">
              <Activity className="h-3.5 w-3.5 animate-pulse" />
              {runningLabel}
            </div>
          )}
          {errorMsg && <p className="font-mono text-xs text-red-600 dark:text-red-400">{errorMsg}</p>}
        </div>
      </section>

      {/* Editorial Head-to-Head Comparison */}
      <section className="space-y-8 border-y border-[var(--ef-border)] py-10">
        <div className="flex flex-wrap items-baseline justify-between gap-4">
          <div>
            <span className="font-mono text-xs uppercase tracking-[0.12em] text-[var(--ef-muted)]">
              Latest Comparison · {selectedOp}
            </span>
            <h2 className="font-editorial text-3xl text-[var(--ef-ink)]">
              {speedupRatio !== null ? (
                speedupRatio >= 1 ? (
                  <>
                    Rust achieved{' '}
                    <span className="italic text-[var(--ef-accent)]">
                      {speedupRatio.toFixed(2)}×
                    </span>{' '}
                    Go throughput
                  </>
                ) : (
                  <>
                    Go achieved{' '}
                    <span className="italic text-[var(--ef-sage)]">
                      {(1 / speedupRatio).toFixed(2)}×
                    </span>{' '}
                    Rust throughput
                  </>
                )
              ) : (
                'Run both Go and Rust to compare side-by-side.'
              )}
            </h2>
          </div>

          {runs.length > 0 && (
            <button
              type="button"
              onClick={handleDownloadReport}
              className="inline-flex items-center gap-1.5 rounded-full border border-[var(--ef-border)] px-3.5 py-1.5 font-mono text-xs text-[var(--ef-muted)] hover:text-[var(--ef-ink)]"
            >
              <Download className="h-3.5 w-3.5" />
              Export JSON
            </button>
          )}
        </div>

        {/* Comparative Bars */}
        <div className="grid grid-cols-1 gap-10 md:grid-cols-2">
          <ComparisonBarGroup
            title="Completed Throughput (higher is faster)"
            goVal={latestGo?.metrics.complete_jobs_per_s ?? null}
            rustVal={latestRust?.metrics.complete_jobs_per_s ?? null}
            maxVal={maxThroughput}
            format={(v) => `${v.toFixed(1)} jobs/s`}
          />
          <ComparisonBarGroup
            title="p95 Execution Latency (lower is faster)"
            goVal={latestGo?.metrics.exec_p95_ms ?? null}
            rustVal={latestRust?.metrics.exec_p95_ms ?? null}
            maxVal={maxP95}
            format={(v) => formatDurationMs(v)}
          />
        </div>

        {/* Inline Typography Metrics */}
        {(latestGo || latestRust) && (
          <div className="grid grid-cols-1 gap-6 pt-4 md:grid-cols-2">
            <RuntimeSummaryColumn label="Go Worker" accent="var(--ef-sage)" run={latestGo} />
            <RuntimeSummaryColumn label="Rust Worker" accent="var(--ef-accent)" run={latestRust} />
          </div>
        )}
      </section>

      {/* Expandable Methodology */}
      <section>
        <button
          type="button"
          onClick={() => setMethodologyOpen((o) => !o)}
          className="flex w-full items-center justify-between border-b border-[var(--ef-border)] py-4 text-left"
        >
          <span className="font-mono text-xs uppercase tracking-[0.12em] text-[var(--ef-ink)]">
            Benchmark Methodology &amp; Codec Transparency
          </span>
          {methodologyOpen ? (
            <ChevronUp className="h-4 w-4 text-[var(--ef-muted)]" />
          ) : (
            <ChevronDown className="h-4 w-4 text-[var(--ef-muted)]" />
          )}
        </button>
        {methodologyOpen && (
          <div className="grid grid-cols-1 gap-6 py-5 text-sm leading-relaxed text-[var(--ef-ink-secondary)] md:grid-cols-3">
            <div>
              <h3 className="font-mono text-xs font-medium uppercase text-[var(--ef-ink)]">
                End-to-End Scope
              </h3>
              <p className="mt-1.5">
                Each run creates real PostgreSQL job rows + transactional outbox rows, publishes via
                RabbitMQ direct routing to the target runtime lane, executes in the worker pool, and
                polls until completion.
              </p>
            </div>
            <div>
              <h3 className="font-mono text-xs font-medium uppercase text-[var(--ef-ink)]">
                Codec &amp; Library Differences
              </h3>
              <p className="mt-1.5">
                Go uses <code className="font-mono text-xs">disintegration/imaging</code> + stdlib
                JPEG/PNG codecs; Rust uses the <code className="font-mono text-xs">image</code>{' '}
                crate with <code className="font-mono text-xs">zune-jpeg</code> and Catmull-Rom
                resampling on a bounded Rayon thread pool.
              </p>
            </div>
            <div>
              <h3 className="font-mono text-xs font-medium uppercase text-[var(--ef-ink)]">
                Release Parity
              </h3>
              <p className="mt-1.5">
                Always compare optimized Go builds against Rust{' '}
                <code className="font-mono text-xs">--release</code> binaries. Checksums are
                verified byte-for-byte identical across runtimes.
              </p>
            </div>
          </div>
        )}
      </section>

      {/* History Table */}
      <section className="space-y-4">
        <h2 className="font-editorial text-2xl text-[var(--ef-ink)]">Recorded runs</h2>
        {runs.filter((r) => r.metrics && r.metrics.jobs_succeeded > 0).length === 0 ? (
          <p className="py-6 text-sm text-[var(--ef-muted)]">
            No completed benchmark runs recorded yet. Launch a Go or Rust run above to populate this
            ledger.
          </p>
        ) : (
          <div className="overflow-x-auto border-y border-[var(--ef-border)]">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-[var(--ef-border)] font-mono uppercase tracking-[0.08em] text-[var(--ef-muted)]">
                <tr>
                  <th className="py-3 pr-4">Runtime</th>
                  <th className="py-3 pr-4">Operation</th>
                  <th className="py-3 pr-4">Jobs</th>
                  <th className="py-3 pr-4">Throughput</th>
                  <th className="py-3 pr-4">p50 / p95 Exec</th>
                  <th className="py-3 pr-4">e2e p95</th>
                  <th className="py-3 text-right">Recorded</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[var(--ef-border)] font-mono">
                {runs
                  .filter((r) => r.metrics && r.metrics.jobs_succeeded > 0)
                  .map((r) => (
                    <tr key={r.id}>
                      <td className="py-3 pr-4">
                        <span
                          className="inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-[11px] font-medium"
                          style={{
                            backgroundColor:
                              r.runtime === 'rust'
                                ? 'color-mix(in srgb, var(--ef-accent) 14%, transparent)'
                                : 'color-mix(in srgb, var(--ef-sage) 16%, transparent)',
                            color: r.runtime === 'rust' ? 'var(--ef-accent)' : 'var(--ef-sage)',
                          }}
                        >
                          {r.runtime}
                        </span>
                      </td>
                      <td className="py-3 pr-4 text-[var(--ef-ink)]">{r.operation}</td>
                      <td className="py-3 pr-4 text-[var(--ef-muted)]">
                        {r.metrics.jobs_succeeded}/{r.job_count}
                      </td>
                      <td className="py-3 pr-4 font-medium text-[var(--ef-ink)]">
                        {r.metrics.complete_jobs_per_s.toFixed(2)} jobs/s
                      </td>
                      <td className="py-3 pr-4 text-[var(--ef-muted)]">
                        {formatDurationMs(r.metrics.exec_p50_ms)} /{' '}
                        {formatDurationMs(r.metrics.exec_p95_ms)}
                      </td>
                      <td className="py-3 pr-4 text-[var(--ef-muted)]">
                        {formatDurationMs(r.metrics.e2e_p95_ms)}
                      </td>
                      <td className="py-3 text-right text-[var(--ef-muted)]">
                        {formatRelativeTime(r.created_at)}
                      </td>
                    </tr>
                  ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </div>
  );
}

function ComparisonBarGroup({
  title,
  goVal,
  rustVal,
  maxVal,
  format,
}: {
  title: string;
  goVal: number | null;
  rustVal: number | null;
  maxVal: number;
  format: (v: number) => string;
}) {
  return (
    <div className="space-y-4">
      <p className="font-mono text-xs uppercase tracking-[0.1em] text-[var(--ef-muted)]">{title}</p>
      <div className="space-y-3">
        <div>
          <div className="mb-1 flex justify-between font-mono text-xs">
            <span className="text-[var(--ef-sage)]">Go</span>
            <span className="text-[var(--ef-ink)]">{goVal !== null ? format(goVal) : '—'}</span>
          </div>
          <div className="h-3 w-full overflow-hidden rounded-full bg-[var(--ef-surface)]">
            <motion.div
              className="h-full rounded-full"
              style={{ backgroundColor: 'var(--ef-sage)' }}
              initial={{ width: 0 }}
              animate={{
                width: goVal !== null ? `${Math.max(4, (goVal / maxVal) * 100)}%` : '0%',
              }}
              transition={{ duration: 0.5, ease: 'easeOut' }}
            />
          </div>
        </div>
        <div>
          <div className="mb-1 flex justify-between font-mono text-xs">
            <span className="text-[var(--ef-accent)]">Rust</span>
            <span className="text-[var(--ef-ink)]">{rustVal !== null ? format(rustVal) : '—'}</span>
          </div>
          <div className="h-3 w-full overflow-hidden rounded-full bg-[var(--ef-surface)]">
            <motion.div
              className="h-full rounded-full"
              style={{ backgroundColor: 'var(--ef-accent)' }}
              initial={{ width: 0 }}
              animate={{
                width: rustVal !== null ? `${Math.max(4, (rustVal / maxVal) * 100)}%` : '0%',
              }}
              transition={{ duration: 0.5, ease: 'easeOut' }}
            />
          </div>
        </div>
      </div>
    </div>
  );
}

function RuntimeSummaryColumn({
  label,
  accent,
  run,
}: {
  label: string;
  accent: string;
  run: BenchmarkRun | null;
}) {
  return (
    <div className="border-t-2 pt-4" style={{ borderColor: accent }}>
      <div className="flex items-center justify-between">
        <span className="font-mono text-xs uppercase tracking-[0.1em]" style={{ color: accent }}>
          {label}
        </span>
        {run && run.metrics.jobs_failed === 0 && (
          <span className="inline-flex items-center gap-1 font-mono text-[11px] text-[var(--ef-sage)]">
            <CheckCircle2 className="h-3.5 w-3.5" />
            {run.metrics.jobs_succeeded}/{run.job_count} ok
          </span>
        )}
      </div>
      {run ? (
        <dl className="mt-3 grid grid-cols-3 gap-4 font-mono text-xs">
          <div>
            <dt className="text-[var(--ef-muted)]">Mean exec</dt>
            <dd className="mt-0.5 text-sm text-[var(--ef-ink)]">
              {formatDurationMs(run.metrics.exec_mean_ms)}
            </dd>
          </div>
          <div>
            <dt className="text-[var(--ef-muted)]">Queue p50</dt>
            <dd className="mt-0.5 text-sm text-[var(--ef-ink)]">
              {formatDurationMs(run.metrics.queue_wait_p50_ms)}
            </dd>
          </div>
          <div>
            <dt className="text-[var(--ef-muted)]">e2e p95</dt>
            <dd className="mt-0.5 text-sm text-[var(--ef-ink)]">
              {formatDurationMs(run.metrics.e2e_p95_ms)}
            </dd>
          </div>
        </dl>
      ) : (
        <p className="mt-3 text-xs text-[var(--ef-muted)]">No run recorded for this operation yet.</p>
      )}
    </div>
  );
}
