import { useEffect, useMemo, useRef, useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { ArrowRight, Layers, Trash2, Upload } from 'lucide-react';
import { AnimatePresence, motion } from 'motion/react';
import { ApiError, createBatch, listBatches, uploadArtifact } from '../lib/api';
import { formatBytes, formatRelativeTime, jobTypeLabel, shortId } from '../lib/format';
import type { JobPriority, JobRuntime } from '../lib/types';

const MAX_FILES = 100;
const MAX_TOTAL_BYTES = 250 * 1024 * 1024;

type BatchOp = 'image.resize' | 'image.convert' | 'image.compress' | 'file.checksum' | 'csv.analyze';

interface StagedFile {
  id: string;
  file: File;
  previewUrl?: string;
}

export function BatchesPage() {
  const navigate = useNavigate();
  const inputRef = useRef<HTMLInputElement>(null);

  const [name, setName] = useState('');
  const [operation, setOperation] = useState<BatchOp>('image.resize');
  const [priority, setPriority] = useState<JobPriority>('normal');
  const [requestedRuntime, setRequestedRuntime] = useState<JobRuntime>('auto');
  const [files, setFiles] = useState<StagedFile[]>([]);
  const [dragActive, setDragActive] = useState(false);

  // Shared parameters
  const [width, setWidth] = useState(800);
  const [preserveAspect, setPreserveAspect] = useState(true);
  const [targetFormat, setTargetFormat] = useState<'jpeg' | 'png'>('jpeg');
  const [quality, setQuality] = useState(75);

  const [submitting, setSubmitting] = useState(false);
  const [uploadProgress, setUploadProgress] = useState<string | null>(null);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const batchesQuery = useQuery({
    queryKey: ['batches'],
    queryFn: () => listBatches(20, 0),
    refetchInterval: 4000,
  });

  useEffect(() => {
    return () => {
      files.forEach((f) => {
        if (f.previewUrl) URL.revokeObjectURL(f.previewUrl);
      });
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const totalBytes = useMemo(
    () => files.reduce((sum, item) => sum + item.file.size, 0),
    [files],
  );

  const addFiles = (incoming: FileList | File[]) => {
    setErrorMessage(null);
    const list = Array.from(incoming);
    if (files.length + list.length > MAX_FILES) {
      setErrorMessage(`Batches support up to ${MAX_FILES} files.`);
      return;
    }
    const addedBytes = list.reduce((s, f) => s + f.size, 0);
    if (totalBytes + addedBytes > MAX_TOTAL_BYTES) {
      setErrorMessage(`Total batch upload size cannot exceed ${formatBytes(MAX_TOTAL_BYTES)}.`);
      return;
    }

    const staged: StagedFile[] = list.map((file) => ({
      id: `${file.name}-${file.size}-${Math.random().toString(36).slice(2, 8)}`,
      file,
      previewUrl: file.type.startsWith('image/') ? URL.createObjectURL(file) : undefined,
    }));
    setFiles((prev) => [...prev, ...staged]);
  };

  const removeFile = (id: string) => {
    setFiles((prev) => {
      const target = prev.find((f) => f.id === id);
      if (target?.previewUrl) URL.revokeObjectURL(target.previewUrl);
      return prev.filter((f) => f.id !== id);
    });
  };

  const buildPayload = (): Record<string, unknown> => {
    if (operation === 'image.resize') {
      return { width: Number(width) || 800, preserve_aspect_ratio: preserveAspect, quality: 88 };
    }
    if (operation === 'image.convert') {
      return { target_format: targetFormat, quality: Number(quality) || 85, background: '#FFFFFF' };
    }
    if (operation === 'image.compress') {
      return { quality: Number(quality) || 65 };
    }
    if (operation === 'csv.analyze') {
      return { has_header: true, delimiter: ',' };
    }
    return { algorithm: 'sha256' };
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrorMessage(null);
    if (files.length === 0) {
      setErrorMessage('Add at least one file to submit a batch.');
      return;
    }

    setSubmitting(true);
    try {
      const uploadedIDs: string[] = [];
      for (let i = 0; i < files.length; i++) {
        setUploadProgress(`Uploading ${i + 1} of ${files.length}...`);
        const art = await uploadArtifact(files[i].file);
        uploadedIDs.push(art.id);
      }
      setUploadProgress('Submitting batch...');
      const created = await createBatch({
        name: name.trim() || undefined,
        type: operation,
        priority,
        requested_runtime: requestedRuntime,
        payload: buildPayload(),
        input_artifact_ids: uploadedIDs,
      });
      navigate(`/batches/${created.id}`);
    } catch (err) {
      setErrorMessage(
        err instanceof ApiError ? `${err.code}: ${err.message}` : 'Batch submission failed.',
      );
    } finally {
      setSubmitting(false);
      setUploadProgress(null);
    }
  };

  const batches = batchesQuery.data?.items ?? [];

  return (
    <div className="space-y-14">
      <header>
        <span className="font-mono text-xs uppercase tracking-[0.12em] text-[var(--ef-muted)]">
          Bulk Parallel Execution
        </span>
        <h1 className="text-display-lg mt-1 text-[var(--ef-ink)]">
          Process an entire <span className="italic">collection</span> at once.
        </h1>
        <p className="mt-2 max-w-2xl text-sm text-[var(--ef-muted)]">
          Drop up to {MAX_FILES} files ({formatBytes(MAX_TOTAL_BYTES)} aggregate), configure one
          shared operation, track live item-level progress, retry failed items independently, and
          download all outputs as a streamed ZIP archive.
        </p>
      </header>

      <form onSubmit={handleSubmit} className="grid grid-cols-1 gap-10 lg:grid-cols-12">
        {/* Left: Dropzone & Staged Files */}
        <div className="space-y-5 lg:col-span-7">
          <div
            onDragOver={(e) => {
              e.preventDefault();
              setDragActive(true);
            }}
            onDragLeave={() => setDragActive(false)}
            onDrop={(e) => {
              e.preventDefault();
              setDragActive(false);
              if (e.dataTransfer.files?.length) addFiles(e.dataTransfer.files);
            }}
            onClick={() => inputRef.current?.click()}
            role="button"
            tabIndex={0}
            onKeyDown={(e) => {
              if (e.key === 'Enter' || e.key === ' ') {
                e.preventDefault();
                inputRef.current?.click();
              }
            }}
            className={`cursor-pointer rounded-2xl border border-dashed p-8 text-center transition-colors ${
              dragActive
                ? 'border-[var(--ef-accent)] bg-[var(--ef-accent-soft)]'
                : 'border-[var(--ef-border-strong)] bg-[var(--ef-surface-elevated)] hover:border-[var(--ef-ink)]'
            }`}
          >
            <input
              ref={inputRef}
              type="file"
              multiple
              aria-label="Select multiple files for batch"
              className="hidden"
              onChange={(e) => {
                if (e.target.files?.length) addFiles(e.target.files);
                e.target.value = '';
              }}
            />
            <Upload className="mx-auto h-6 w-6 text-[var(--ef-muted)]" />
            <p className="mt-2.5 text-sm font-medium text-[var(--ef-ink)]">
              Drop multiple files here, or click to select
            </p>
            <p className="mt-1 font-mono text-xs text-[var(--ef-muted)]">
              {files.length} / {MAX_FILES} files selected · {formatBytes(totalBytes)} total
            </p>
          </div>

          {files.length > 0 && (
            <div className="space-y-2">
              <div className="flex items-center justify-between">
                <span className="font-mono text-xs uppercase tracking-[0.08em] text-[var(--ef-muted)]">
                  Staged Files ({files.length})
                </span>
                <button
                  type="button"
                  onClick={() => {
                    files.forEach((f) => f.previewUrl && URL.revokeObjectURL(f.previewUrl));
                    setFiles([]);
                  }}
                  className="font-mono text-xs text-[var(--ef-muted)] hover:text-[var(--ef-danger)]"
                >
                  Clear all
                </button>
              </div>
              <ul className="max-h-80 divide-y divide-[var(--ef-border)] overflow-y-auto rounded-xl border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)]">
                <AnimatePresence initial={false}>
                  {files.map((item) => (
                    <motion.li
                      key={item.id}
                      initial={{ opacity: 0, y: -4 }}
                      animate={{ opacity: 1, y: 0 }}
                      exit={{ opacity: 0, height: 0 }}
                      className="flex items-center justify-between gap-3 px-3.5 py-2.5"
                    >
                      <div className="flex min-w-0 items-center gap-3">
                        {item.previewUrl ? (
                          <img
                            src={item.previewUrl}
                            alt=""
                            className="h-9 w-9 shrink-0 rounded border border-[var(--ef-border)] object-cover"
                          />
                        ) : (
                          <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded border border-[var(--ef-border)] bg-[var(--ef-surface)] font-mono text-[10px] text-[var(--ef-muted)]">
                            FILE
                          </span>
                        )}
                        <div className="min-w-0">
                          <p className="truncate text-sm text-[var(--ef-ink)]">{item.file.name}</p>
                          <p className="font-mono text-[11px] text-[var(--ef-muted)]">
                            {formatBytes(item.file.size)}
                          </p>
                        </div>
                      </div>
                      <button
                        type="button"
                        onClick={() => removeFile(item.id)}
                        aria-label={`Remove ${item.file.name}`}
                        className="rounded p-1.5 text-[var(--ef-muted)] hover:text-[var(--ef-danger)]"
                      >
                        <Trash2 className="h-4 w-4" />
                      </button>
                    </motion.li>
                  ))}
                </AnimatePresence>
              </ul>
            </div>
          )}
        </div>

        {/* Right: Shared Configuration */}
        <div className="space-y-5 lg:col-span-5">
          <div className="rounded-2xl border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] p-6 space-y-5">
            <span className="font-mono text-xs uppercase tracking-[0.1em] text-[var(--ef-muted)]">
              Shared Batch Settings
            </span>

            <label className="block space-y-1.5">
              <span className="text-xs font-medium text-[var(--ef-ink-secondary)]">
                Batch Label (optional)
              </span>
              <input
                type="text"
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="e.g. Product gallery thumbnails"
                className="w-full rounded-lg border border-[var(--ef-border)] bg-[var(--ef-bg)] px-3 py-2 text-sm text-[var(--ef-ink)]"
              />
            </label>

            <label className="block space-y-1.5">
              <span className="text-xs font-medium text-[var(--ef-ink-secondary)]">Operation</span>
              <select
                value={operation}
                onChange={(e) => setOperation(e.target.value as BatchOp)}
                className="w-full rounded-lg border border-[var(--ef-border)] bg-[var(--ef-bg)] px-3 py-2 text-sm text-[var(--ef-ink)]"
              >
                <option value="image.resize">Image Resize</option>
                <option value="image.convert">Image Conversion</option>
                <option value="image.compress">Image Compress</option>
                <option value="file.checksum">File Checksum (SHA-256)</option>
                <option value="csv.analyze">CSV Analyze</option>
              </select>
            </label>

            <div className="space-y-1.5">
              <span className="text-xs font-medium text-[var(--ef-ink-secondary)]">
                Execution Runtime
              </span>
              <div className="grid grid-cols-3 gap-2">
                {(['auto', 'go', 'rust'] as JobRuntime[]).map((rt) => {
                  const disabled = operation === 'csv.analyze' && rt === 'rust';
                  return (
                    <button
                      key={rt}
                      type="button"
                      disabled={disabled}
                      onClick={() => setRequestedRuntime(rt)}
                      className={`rounded-full py-1.5 font-mono text-xs uppercase transition-colors ${
                        requestedRuntime === rt
                          ? 'bg-[var(--ef-ink)] text-[var(--ef-bg)]'
                          : 'border border-[var(--ef-border)] text-[var(--ef-muted)]'
                      } disabled:opacity-35`}
                    >
                      {rt}
                    </button>
                  );
                })}
              </div>
            </div>

            <div className="space-y-1.5">
              <span className="text-xs font-medium text-[var(--ef-ink-secondary)]">Priority</span>
              <div className="grid grid-cols-4 gap-2">
                {(['low', 'normal', 'high', 'critical'] as JobPriority[]).map((p) => (
                  <button
                    key={p}
                    type="button"
                    onClick={() => setPriority(p)}
                    className={`rounded-full py-1.5 font-mono text-[11px] uppercase ${
                      priority === p
                        ? 'bg-[var(--ef-ink)] text-[var(--ef-bg)]'
                        : 'border border-[var(--ef-border)] text-[var(--ef-muted)]'
                    }`}
                  >
                    {p}
                  </button>
                ))}
              </div>
            </div>

            {operation === 'image.resize' && (
              <div className="space-y-3 border-t border-[var(--ef-border)] pt-4">
                <label className="block space-y-1">
                  <span className="text-xs text-[var(--ef-muted)]">Target Width (px)</span>
                  <input
                    type="number"
                    min={1}
                    max={10000}
                    value={width}
                    onChange={(e) => setWidth(Number(e.target.value))}
                    className="w-full rounded-lg border border-[var(--ef-border)] bg-[var(--ef-bg)] px-3 py-1.5 font-mono text-sm"
                  />
                </label>
                <label className="inline-flex items-center gap-2 text-xs text-[var(--ef-ink)]">
                  <input
                    type="checkbox"
                    checked={preserveAspect}
                    onChange={(e) => setPreserveAspect(e.target.checked)}
                    className="accent-[var(--ef-accent)]"
                  />
                  Preserve aspect ratio
                </label>
              </div>
            )}

            {(operation === 'image.convert' || operation === 'image.compress') && (
              <div className="space-y-3 border-t border-[var(--ef-border)] pt-4">
                {operation === 'image.convert' && (
                  <div className="flex gap-2">
                    {(['jpeg', 'png'] as const).map((fmt) => (
                      <button
                        key={fmt}
                        type="button"
                        onClick={() => setTargetFormat(fmt)}
                        className={`rounded-full px-3.5 py-1 font-mono text-xs uppercase ${
                          targetFormat === fmt
                            ? 'bg-[var(--ef-ink)] text-[var(--ef-bg)]'
                            : 'border border-[var(--ef-border)] text-[var(--ef-muted)]'
                        }`}
                      >
                        {fmt}
                      </button>
                    ))}
                  </div>
                )}
                <label className="block space-y-1">
                  <span className="text-xs text-[var(--ef-muted)]">JPEG Quality ({quality})</span>
                  <input
                    type="range"
                    min={10}
                    max={100}
                    value={quality}
                    onChange={(e) => setQuality(Number(e.target.value))}
                    className="w-full accent-[var(--ef-accent)]"
                  />
                </label>
              </div>
            )}

            {errorMessage && (
              <div
                role="alert"
                className="rounded-lg border border-[var(--ef-danger)] bg-[var(--ef-danger-soft)] p-3 text-xs text-[var(--ef-danger)]"
              >
                {errorMessage}
              </div>
            )}

            <button
              type="submit"
              disabled={submitting || files.length === 0}
              className="flex w-full items-center justify-center gap-2 rounded-full bg-[var(--ef-accent)] px-5 py-2.5 text-sm font-medium text-white transition-colors hover:bg-[var(--ef-accent-hover)] disabled:opacity-50"
            >
              <Layers className="h-4 w-4" />
              {uploadProgress || `Submit Batch (${files.length} file${files.length === 1 ? '' : 's'})`}
            </button>
          </div>
        </div>
      </form>

      {/* Recent Batches */}
      <section className="space-y-4 border-t border-[var(--ef-border)] pt-10">
        <h2 className="font-editorial text-3xl text-[var(--ef-ink)]">Recent batches</h2>
        {batches.length === 0 ? (
          <p className="text-sm text-[var(--ef-muted)]">
            No batches submitted yet. Drop files above to create your first parallel batch.
          </p>
        ) : (
          <div className="divide-y divide-[var(--ef-border)] border-y border-[var(--ef-border)]">
            {batches.map((b) => (
              <Link
                key={b.id}
                to={`/batches/${b.id}`}
                className="grid grid-cols-1 items-center gap-3 py-4 transition-colors hover:bg-[var(--ef-surface)]/55 sm:grid-cols-12 sm:px-2"
              >
                <div className="sm:col-span-4">
                  <p className="text-sm font-medium text-[var(--ef-ink)]">{b.name}</p>
                  <p className="font-mono text-xs text-[var(--ef-muted)]">
                    #{shortId(b.id)} · {jobTypeLabel(b.type)} · {b.priority_label}
                  </p>
                </div>
                <div className="sm:col-span-4">
                  <div className="h-1.5 w-full overflow-hidden rounded-full bg-[var(--ef-surface)]">
                    <div
                      className="h-full rounded-full transition-all"
                      style={{
                        width: `${Math.round(b.progress.percent_complete)}%`,
                        backgroundColor:
                          b.progress.failed + b.progress.dead_lettered > 0
                            ? 'var(--ef-amber)'
                            : 'var(--ef-sage)',
                      }}
                    />
                  </div>
                  <p className="mt-1 font-mono text-[11px] text-[var(--ef-muted)]">
                    {b.progress.succeeded}/{b.progress.total} succeeded
                    {b.progress.failed + b.progress.dead_lettered > 0
                      ? ` · ${b.progress.failed + b.progress.dead_lettered} failed`
                      : ''}
                  </p>
                </div>
                <div className="font-mono text-xs uppercase text-[var(--ef-muted)] sm:col-span-2">
                  {b.status.replace('_', ' ')}
                </div>
                <div className="flex items-center justify-between font-mono text-xs text-[var(--ef-muted)] sm:col-span-2 sm:justify-end sm:gap-2">
                  <span>{formatRelativeTime(b.created_at)}</span>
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
