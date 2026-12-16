import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Link } from 'react-router-dom';
import { AlertTriangle, Copy, Download, FolderSearch, Trash2, Upload } from 'lucide-react';
import { artifactDownloadUrl, createJob, getJob, uploadArtifact } from '../lib/api';
import { formatBytes, formatDurationMs } from '../lib/format';

interface DatasetResult {
  file_count: number;
  supported_count: number;
  unsupported_count: number;
  corrupted_count: number;
  total_size_bytes: number;
  mean_size_bytes: number;
  format_counts: Record<string, number>;
  dimension_distribution: Record<string, number>;
  duplicate_groups: Array<{ blake3: string; count: number; files: string[] }>;
  corrupted_files: Array<{ filename: string; error?: string }>;
  csv_artifact_id?: string;
  json_artifact_id?: string;
  processing_ms?: number;
}

export function DatasetInspectPage() {
  const [files, setFiles] = useState<File[]>([]);
  const [computeRgb, setComputeRgb] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const [jobId, setJobId] = useState<string | null>(null);

  const jobQuery = useQuery({
    queryKey: ['job', jobId],
    queryFn: () => getJob(jobId!),
    enabled: Boolean(jobId),
    refetchInterval: (q) => {
      const st = q.state.data?.status;
      return st === 'succeeded' || st === 'failed' || st === 'dead_lettered' || st === 'cancelled'
        ? false
        : 1200;
    },
  });

  const handleAddFiles = (incoming: FileList | null) => {
    if (!incoming) return;
    setFiles((prev) => [...prev, ...Array.from(incoming)].slice(0, 100));
  };

  const handleInspect = async () => {
    if (files.length === 0) return;
    setSubmitting(true);
    setErrorMsg(null);
    try {
      const artifactIds: string[] = [];
      for (const file of files) {
        const art = await uploadArtifact(file);
        artifactIds.push(art.id);
      }
      const job = await createJob({
        type: 'dataset.inspect',
        requested_runtime: 'rust',
        priority: 'high',
        payload: {
          artifact_ids: artifactIds,
          compute_rgb_stats: computeRgb,
        },
      });
      setJobId(job.id);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Failed to submit dataset inspection');
    } finally {
      setSubmitting(false);
    }
  };

  const job = jobQuery.data;
  const result = (job?.result as DatasetResult | undefined) ?? null;
  const totalBytes = files.reduce((acc, f) => acc + f.size, 0);

  const dimEntries = result ? Object.entries(result.dimension_distribution ?? {}) : [];
  const maxDimCount = Math.max(...dimEntries.map(([, c]) => c), 1);

  return (
    <div className="space-y-12">
      <header className="border-b border-[var(--ef-border)] pb-8">
        <span className="font-mono text-xs uppercase tracking-[0.14em] text-[var(--ef-accent)]">
          Rust-Native Workload · dataset.inspect
        </span>
        <h1 className="text-display-lg mt-2 text-[var(--ef-ink)]">
          Dataset <span className="italic">inspection.</span>
        </h1>
        <p className="mt-3 max-w-2xl text-sm leading-relaxed text-[var(--ef-ink-secondary)]">
          Upload a batch of images to stream-inspect dimensions, detect exact duplicates via BLAKE3,
          flag corrupted files, and generate downloadable JSON &amp; CSV manifests in bounded memory.
        </p>
      </header>

      {/* Multi-file Dropzone */}
      <section className="grid grid-cols-1 gap-8 lg:grid-cols-12">
        <div className="space-y-4 lg:col-span-7">
          <label
            onDragOver={(e) => e.preventDefault()}
            onDrop={(e) => {
              e.preventDefault();
              handleAddFiles(e.dataTransfer.files);
            }}
            className="flex cursor-pointer flex-col items-center justify-center rounded-2xl border border-dashed border-[var(--ef-border-strong)] bg-[var(--ef-surface-elevated)] px-6 py-12 text-center transition-colors hover:border-[var(--ef-accent)]"
          >
            <Upload className="h-7 w-7 text-[var(--ef-muted)]" />
            <span className="mt-3 font-editorial text-2xl text-[var(--ef-ink)]">
              Drop images or click to select
            </span>
            <span className="mt-1 font-mono text-xs text-[var(--ef-muted)]">
              PNG, JPEG, or test files · up to 100 items
            </span>
            <input
              type="file"
              multiple
              className="hidden"
              onChange={(e) => handleAddFiles(e.target.files)}
            />
          </label>

          {files.length > 0 && (
            <div className="divide-y divide-[var(--ef-border)] border-y border-[var(--ef-border)]">
              {files.map((f, idx) => (
                <div key={`${f.name}-${idx}`} className="flex items-center justify-between py-2.5 text-xs">
                  <span className="truncate font-mono text-[var(--ef-ink)]">{f.name}</span>
                  <div className="flex items-center gap-3">
                    <span className="font-mono text-[var(--ef-muted)]">{formatBytes(f.size)}</span>
                    <button
                      type="button"
                      onClick={() => setFiles((prev) => prev.filter((_, i) => i !== idx))}
                      className="text-[var(--ef-muted)] hover:text-[var(--ef-accent)]"
                      aria-label={`Remove ${f.name}`}
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>

        <div className="flex flex-col justify-between gap-6 rounded-2xl border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] p-6 lg:col-span-5">
          <div className="space-y-4">
            <span className="font-mono text-[11px] uppercase tracking-[0.12em] text-[var(--ef-muted)]">
              Inspection Options
            </span>
            <div className="flex justify-between font-mono text-xs text-[var(--ef-ink)]">
              <span>Selected files</span>
              <span>
                {files.length} ({formatBytes(totalBytes)})
              </span>
            </div>
            <label className="flex cursor-pointer items-center gap-2.5 text-sm text-[var(--ef-ink)]">
              <input
                type="checkbox"
                checked={computeRgb}
                onChange={(e) => setComputeRgb(e.target.checked)}
                className="accent-[var(--ef-accent)]"
              />
              Compute per-image RGB channel means
            </label>
          </div>

          <div className="space-y-3">
            <button
              type="button"
              disabled={files.length === 0 || submitting}
              onClick={() => void handleInspect()}
              className="inline-flex w-full items-center justify-center gap-2 rounded-full bg-[var(--ef-accent)] px-5 py-2.5 text-sm font-medium text-white transition-opacity hover:opacity-90 disabled:opacity-40"
            >
              <FolderSearch className="h-4 w-4" />
              {submitting ? 'Uploading & Dispatching...' : 'Inspect Dataset on Rust'}
            </button>
            {errorMsg && <p className="font-mono text-xs text-red-600 dark:text-red-400">{errorMsg}</p>}
          </div>
        </div>
      </section>

      {/* Live Inspection Result */}
      {job && (
        <section className="space-y-8 border-t border-[var(--ef-border)] pt-10">
          <div className="flex flex-wrap items-center justify-between gap-4">
            <div>
              <span className="font-mono text-xs uppercase tracking-[0.12em] text-[var(--ef-muted)]">
                Job {job.id.slice(0, 8)} · status: {job.status} · runtime:{' '}
                {job.executed_runtime ?? job.requested_runtime ?? 'rust'}
              </span>
              <h2 className="font-editorial text-3xl text-[var(--ef-ink)]">Inspection manifest</h2>
            </div>
            <div className="flex flex-wrap items-center gap-2.5">
              {result?.json_artifact_id && (
                <a
                  href={artifactDownloadUrl(result.json_artifact_id)}
                  className="inline-flex items-center gap-1.5 rounded-full border border-[var(--ef-border)] px-3.5 py-1.5 font-mono text-xs text-[var(--ef-ink)] hover:border-[var(--ef-ink)]"
                >
                  <Download className="h-3.5 w-3.5" />
                  Manifest JSON
                </a>
              )}
              {result?.csv_artifact_id && (
                <a
                  href={artifactDownloadUrl(result.csv_artifact_id)}
                  className="inline-flex items-center gap-1.5 rounded-full border border-[var(--ef-border)] px-3.5 py-1.5 font-mono text-xs text-[var(--ef-ink)] hover:border-[var(--ef-ink)]"
                >
                  <Download className="h-3.5 w-3.5" />
                  Manifest CSV
                </a>
              )}
              <Link
                to={`/jobs/${job.id}`}
                className="font-mono text-xs text-[var(--ef-accent)] underline underline-offset-4"
              >
                Full job timeline →
              </Link>
            </div>
          </div>

          {result && (
            <>
              <dl className="grid grid-cols-2 gap-6 border-y border-[var(--ef-border)] py-6 font-mono sm:grid-cols-3 lg:grid-cols-6">
                <div>
                  <dt className="text-[11px] uppercase text-[var(--ef-muted)]">Files</dt>
                  <dd className="mt-1 text-2xl text-[var(--ef-ink)]">{result.file_count}</dd>
                </div>
                <div>
                  <dt className="text-[11px] uppercase text-[var(--ef-muted)]">Supported</dt>
                  <dd className="mt-1 text-2xl text-[var(--ef-sage)]">{result.supported_count}</dd>
                </div>
                <div>
                  <dt className="text-[11px] uppercase text-[var(--ef-muted)]">Corrupted</dt>
                  <dd className="mt-1 text-2xl text-[var(--ef-accent)]">{result.corrupted_count}</dd>
                </div>
                <div>
                  <dt className="text-[11px] uppercase text-[var(--ef-muted)]">Duplicate groups</dt>
                  <dd className="mt-1 text-2xl text-[var(--ef-ink)]">
                    {result.duplicate_groups?.length ?? 0}
                  </dd>
                </div>
                <div>
                  <dt className="text-[11px] uppercase text-[var(--ef-muted)]">Total size</dt>
                  <dd className="mt-1 text-xl text-[var(--ef-ink)]">
                    {formatBytes(result.total_size_bytes)}
                  </dd>
                </div>
                <div>
                  <dt className="text-[11px] uppercase text-[var(--ef-muted)]">Rust duration</dt>
                  <dd className="mt-1 text-xl text-[var(--ef-ink)]">
                    {result.processing_ms != null ? formatDurationMs(result.processing_ms) : '—'}
                  </dd>
                </div>
              </dl>

              <div className="grid grid-cols-1 gap-10 lg:grid-cols-2">
                {/* Dimension Distribution */}
                <div className="space-y-3">
                  <h3 className="font-mono text-xs uppercase tracking-[0.12em] text-[var(--ef-muted)]">
                    Dimension Distribution
                  </h3>
                  {dimEntries.length === 0 ? (
                    <p className="text-xs text-[var(--ef-muted)]">No valid image dimensions decoded.</p>
                  ) : (
                    <div className="space-y-2.5">
                      {dimEntries.map(([dim, count]) => (
                        <div key={dim} className="space-y-1">
                          <div className="flex justify-between font-mono text-xs">
                            <span className="text-[var(--ef-ink)]">{dim}</span>
                            <span className="text-[var(--ef-muted)]">{count} files</span>
                          </div>
                          <div className="h-2 w-full overflow-hidden rounded-full bg-[var(--ef-surface)]">
                            <div
                              className="h-full rounded-full bg-[var(--ef-sage)]"
                              style={{ width: `${(count / maxDimCount) * 100}%` }}
                            />
                          </div>
                        </div>
                      ))}
                    </div>
                  )}
                </div>

                {/* Duplicates & Corrupted */}
                <div className="space-y-6">
                  <div className="space-y-2.5">
                    <h3 className="font-mono text-xs uppercase tracking-[0.12em] text-[var(--ef-muted)]">
                      Duplicate Groups (BLAKE3)
                    </h3>
                    {result.duplicate_groups?.length ? (
                      result.duplicate_groups.map((g) => (
                        <div
                          key={g.blake3}
                          className="rounded-xl border border-[var(--ef-border)] p-3 font-mono text-xs"
                        >
                          <div className="flex items-center gap-1.5 text-[var(--ef-accent)]">
                            <Copy className="h-3.5 w-3.5" />
                            <span>{g.count} identical files</span>
                            <span className="text-[var(--ef-muted)]">({g.blake3.slice(0, 12)}…)</span>
                          </div>
                          <p className="mt-1 text-[var(--ef-ink)]">{g.files.join(', ')}</p>
                        </div>
                      ))
                    ) : (
                      <p className="text-xs text-[var(--ef-muted)]">No duplicate images detected.</p>
                    )}
                  </div>

                  {result.corrupted_files?.length > 0 && (
                    <div className="space-y-2">
                      <h3 className="font-mono text-xs uppercase tracking-[0.12em] text-[var(--ef-accent)]">
                        Corrupted Files
                      </h3>
                      {result.corrupted_files.map((c, idx) => (
                        <div
                          key={`${c.filename}-${idx}`}
                          className="flex items-start gap-2 rounded-xl border border-[var(--ef-accent)]/40 p-3 font-mono text-xs"
                        >
                          <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-[var(--ef-accent)]" />
                          <div>
                            <p className="text-[var(--ef-ink)]">{c.filename}</p>
                            <p className="text-[var(--ef-muted)]">{c.error}</p>
                          </div>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              </div>
            </>
          )}
        </section>
      )}
    </div>
  );
}
