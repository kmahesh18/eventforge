import { useEffect, useMemo, useRef, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import {
  ArrowRight,
  Check,
  ChevronDown,
  ChevronUp,
  Copy,
  Download,
  FileCheck2,
  Image as ImageIcon,
  Layers,
  Upload,
} from 'lucide-react';
import { motion } from 'motion/react';
import {
  ApiError,
  artifactDownloadUrl,
  createJob,
  getJob,
  listJobEvents,
  uploadArtifact,
} from '../lib/api';
import { formatBytes, formatDurationMs, formatTimestamp, shortId } from '../lib/format';
import type { Artifact, JobRuntime } from '../lib/types';
import { StatusPill } from '../components/StatusPill';

type OperationType =
  | 'image.resize'
  | 'image.convert'
  | 'image.compress'
  | 'image.thumbnail'
  | 'file.checksum'
  | 'file.blake3'
  | 'csv.analyze';

const OPERATIONS: Array<{
  type: OperationType;
  label: string;
  tagline: string;
  accept: string;
  runtimes: Array<'go' | 'rust'>;
  icon: React.ReactNode;
}> = [
  {
    type: 'image.resize',
    label: 'Image Resize',
    tagline: 'JPEG or PNG · Go & Rust',
    accept: 'image/png,image/jpeg',
    runtimes: ['go', 'rust'],
    icon: <ImageIcon className="h-4 w-4" />,
  },
  {
    type: 'image.convert',
    label: 'Image Conversion',
    tagline: 'PNG ↔ JPEG · Go & Rust',
    accept: 'image/png,image/jpeg',
    runtimes: ['go', 'rust'],
    icon: <Layers className="h-4 w-4" />,
  },
  {
    type: 'image.compress',
    label: 'Image Compress',
    tagline: 'JPEG quality · Go & Rust',
    accept: 'image/png,image/jpeg',
    runtimes: ['go', 'rust'],
    icon: <ImageIcon className="h-4 w-4" />,
  },
  {
    type: 'image.thumbnail',
    label: 'Image Thumbnail',
    tagline: 'Square box · Rust only',
    accept: 'image/png,image/jpeg',
    runtimes: ['rust'],
    icon: <ImageIcon className="h-4 w-4" />,
  },
  {
    type: 'file.checksum',
    label: 'SHA-256 Checksum',
    tagline: 'Streamed · Go & Rust',
    accept: '*/*',
    runtimes: ['go', 'rust'],
    icon: <FileCheck2 className="h-4 w-4" />,
  },
  {
    type: 'file.blake3',
    label: 'BLAKE3 Checksum',
    tagline: 'Streamed · Rust only',
    accept: '*/*',
    runtimes: ['rust'],
    icon: <FileCheck2 className="h-4 w-4" />,
  },
  {
    type: 'csv.analyze',
    label: 'CSV Analyze',
    tagline: 'Column profile · Go only',
    accept: '.csv,text/csv,text/plain',
    runtimes: ['go'],
    icon: <FileCheck2 className="h-4 w-4" />,
  },
];

export function PlaygroundPage() {
  const [searchParams, setSearchParams] = useSearchParams();
  const initialOp = (searchParams.get('type') as OperationType) || 'image.resize';
  const [operation, setOperation] = useState<OperationType>(
    OPERATIONS.some((o) => o.type === initialOp) ? initialOp : 'image.resize',
  );

  // Step 2: File & uploaded artifact state
  const fileInputRef = useRef<HTMLInputElement>(null);
  const [dragActive, setDragActive] = useState(false);
  const [selectedFile, setSelectedFile] = useState<File | null>(null);
  const [localPreviewUrl, setLocalPreviewUrl] = useState<string | null>(null);
  const [uploadedArtifact, setUploadedArtifact] = useState<Artifact | null>(null);
  const [uploading, setUploading] = useState(false);

  // Step 3: Tailored parameters
  const [width, setWidth] = useState<number>(640);
  const [height, setHeight] = useState<number>(0);
  const [preserveAspect, setPreserveAspect] = useState<boolean>(true);
  const [resizeQuality, setResizeQuality] = useState<number>(88);

  const [targetFormat, setTargetFormat] = useState<'jpeg' | 'png'>('jpeg');
  const [convertQuality, setConvertQuality] = useState<number>(85);
  const [matteColor, setMatteColor] = useState<string>('#FFFFFF');
  const [compressQuality, setCompressQuality] = useState<number>(65);
  const [thumbSize, setThumbSize] = useState<number>(256);
  const [csvHasHeader, setCsvHasHeader] = useState<boolean>(true);

  const [priority, setPriority] = useState<'low' | 'normal' | 'high' | 'critical'>('normal');
  const [requestedRuntime, setRequestedRuntime] = useState<JobRuntime>('auto');
  const [timeoutSec, setTimeoutSec] = useState<number>(120);

  const [idempotencyKey, setIdempotencyKey] = useState<string>('');
  const [showJson, setShowJson] = useState<boolean>(false);

  // Step 4 & 5: Submission & Live Observation
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);
  const [activeJobId, setActiveJobId] = useState<string | null>(null);
  const [elapsedMs, setElapsedMs] = useState<number>(0);
  const [copiedHash, setCopiedHash] = useState(false);

  useEffect(() => {
    return () => {
      if (localPreviewUrl) URL.revokeObjectURL(localPreviewUrl);
    };
  }, [localPreviewUrl]);

  const activeJobQuery = useQuery({
    queryKey: ['job', activeJobId],
    queryFn: () => getJob(activeJobId!),
    enabled: Boolean(activeJobId),
    refetchInterval: (query) => {
      const s = query.state.data?.status;
      if (!s || s === 'pending' || s === 'queued' || s === 'running') return 600;
      return false;
    },
  });

  const activeEventsQuery = useQuery({
    queryKey: ['job-events', activeJobId],
    queryFn: () => listJobEvents(activeJobId!),
    enabled: Boolean(activeJobId),
    refetchInterval: () => {
      const s = activeJobQuery.data?.status;
      if (!s || s === 'pending' || s === 'queued' || s === 'running') return 800;
      return false;
    },
  });

  const activeJob = activeJobQuery.data;

  // Indeterminate real elapsed timer while job is active (never fake percentages).
  useEffect(() => {
    if (
      !activeJob ||
      activeJob.status === 'succeeded' ||
      activeJob.status === 'failed' ||
      activeJob.status === 'cancelled'
    ) {
      return;
    }
    const startTs = new Date(activeJob.created_at).getTime();
    const id = window.setInterval(() => {
      setElapsedMs(Math.max(0, Date.now() - startTs));
    }, 100);
    return () => window.clearInterval(id);
  }, [activeJob]);

  const currentOpMeta = OPERATIONS.find((o) => o.type === operation)!;

  const payload = useMemo<Record<string, unknown>>(() => {
    if (operation === 'image.resize') {
      return {
        width: Number(width) || 0,
        height: Number(height) || 0,
        preserve_aspect_ratio: preserveAspect,
        quality: Number(resizeQuality) || 88,
      };
    }
    if (operation === 'image.convert') {
      return {
        target_format: targetFormat,
        quality: Number(convertQuality) || 85,
        background: matteColor,
      };
    }
    if (operation === 'image.compress') {
      return { quality: Number(compressQuality) || 65 };
    }
    if (operation === 'image.thumbnail') {
      return { size: Number(thumbSize) || 256, quality: 88 };
    }
    if (operation === 'file.blake3') {
      return { algorithm: 'blake3' };
    }
    if (operation === 'csv.analyze') {
      return { has_header: csvHasHeader, delimiter: ',' };
    }
    return { algorithm: 'sha256' };
  }, [
    operation,
    width,
    height,
    preserveAspect,
    resizeQuality,
    targetFormat,
    convertQuality,
    matteColor,
    compressQuality,
    thumbSize,
    csvHasHeader,
  ]);

  const handleSelectOperation = (next: OperationType) => {
    setOperation(next);
    setSearchParams({ type: next }, { replace: true });
    const meta = OPERATIONS.find((o) => o.type === next);
    if (meta && requestedRuntime !== 'auto' && !meta.runtimes.includes(requestedRuntime)) {
      setRequestedRuntime('auto');
    }
    setErrorMessage(null);
  };

  const handleFilePicked = async (file: File) => {
    setErrorMessage(null);
    setSelectedFile(file);
    setUploadedArtifact(null);

    if (localPreviewUrl) URL.revokeObjectURL(localPreviewUrl);
    if (file.type.startsWith('image/')) {
      setLocalPreviewUrl(URL.createObjectURL(file));
    } else {
      setLocalPreviewUrl(null);
    }

    setUploading(true);
    try {
      const art = await uploadArtifact(file);
      setUploadedArtifact(art);
    } catch (err) {
      setErrorMessage(
        err instanceof ApiError
          ? `${err.code}: ${err.message}`
          : 'Failed to upload file to EventForge.',
      );
    } finally {
      setUploading(false);
    }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrorMessage(null);

    if (!uploadedArtifact) {
      setErrorMessage('Please upload a file in Step 2 before submitting.');
      return;
    }

    setSubmitting(true);
    try {
      const created = await createJob({
        type: operation,
        input_artifact_id: uploadedArtifact.id,
        payload,
        priority,
        requested_runtime: requestedRuntime,
        timeout_seconds: timeoutSec,
        idempotency_key: idempotencyKey.trim() || undefined,
      });
      setActiveJobId(created.id);
      setElapsedMs(0);
    } catch (err) {
      setErrorMessage(
        err instanceof ApiError ? `${err.code}: ${err.message}` : 'Job submission failed.',
      );
    } finally {
      setSubmitting(false);
    }
  };

  const checksumValue =
    activeJob?.type === 'file.checksum' && activeJob.result
      ? String(activeJob.result.sha256 || '')
      : '';

  const handleCopyChecksum = async () => {
    if (!checksumValue) return;
    await navigator.clipboard.writeText(checksumValue);
    setCopiedHash(true);
    setTimeout(() => setCopiedHash(false), 1800);
  };

  return (
    <div className="space-y-10">
      <header>
        <span className="font-mono text-xs uppercase tracking-[0.12em] text-[var(--ef-muted)]">
          Interactive Job Playground
        </span>
        <h1 className="text-display-lg mt-1 text-[var(--ef-ink)]">
          Submit real work, <span className="italic">watch it execute.</span>
        </h1>
      </header>

      <div className="grid grid-cols-1 gap-10 lg:grid-cols-12">
        {/* Left: Guided Steps 1–4 */}
        <form onSubmit={handleSubmit} className="space-y-8 lg:col-span-7">
          {/* Step 1: Choose Operation */}
          <fieldset className="space-y-3">
            <legend className="font-mono text-xs uppercase tracking-[0.1em] text-[var(--ef-muted)]">
              Step 1 · Choose Operation
            </legend>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
              {OPERATIONS.map((op) => {
                const selected = op.type === operation;
                return (
                  <button
                    key={op.type}
                    type="button"
                    onClick={() => handleSelectOperation(op.type)}
                    className={`rounded-xl border p-4 text-left transition-all ${
                      selected
                        ? 'border-[var(--ef-accent)] bg-[var(--ef-accent-soft)]'
                        : 'border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] hover:border-[var(--ef-border-strong)]'
                    }`}
                  >
                    <div className="flex items-center gap-2 text-[var(--ef-ink)]">
                      <span className={selected ? 'text-[var(--ef-accent)]' : 'text-[var(--ef-muted)]'}>
                        {op.icon}
                      </span>
                      <span className="text-sm font-medium">{op.label}</span>
                    </div>
                    <p className="mt-1.5 text-xs text-[var(--ef-muted)]">{op.tagline}</p>
                  </button>
                );
              })}
            </div>
          </fieldset>

          {/* Step 2: Upload / Drag File */}
          <div className="space-y-3">
            <span className="block font-mono text-xs uppercase tracking-[0.1em] text-[var(--ef-muted)]">
              Step 2 · Upload Input File
            </span>
            <div
              onDragOver={(e) => {
                e.preventDefault();
                setDragActive(true);
              }}
              onDragLeave={() => setDragActive(false)}
              onDrop={(e) => {
                e.preventDefault();
                setDragActive(false);
                const file = e.dataTransfer.files?.[0];
                if (file) void handleFilePicked(file);
              }}
              onClick={() => fileInputRef.current?.click()}
              role="button"
              tabIndex={0}
              onKeyDown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') {
                  e.preventDefault();
                  fileInputRef.current?.click();
                }
              }}
              className={`cursor-pointer rounded-2xl border border-dashed p-6 transition-colors ${
                dragActive
                  ? 'border-[var(--ef-accent)] bg-[var(--ef-accent-soft)]'
                  : 'border-[var(--ef-border-strong)] bg-[var(--ef-surface-elevated)] hover:border-[var(--ef-ink)]'
              }`}
            >
              <input
                ref={fileInputRef}
                type="file"
                accept={currentOpMeta.accept}
                aria-label="Upload input file"
                className="hidden"
                onChange={(e) => {
                  const file = e.target.files?.[0];
                  if (file) void handleFilePicked(file);
                }}
              />
              {selectedFile ? (
                <div className="flex items-center gap-4">
                  {localPreviewUrl && (
                    <img
                      src={localPreviewUrl}
                      alt="Selected upload preview"
                      className="h-16 w-16 rounded-lg border border-[var(--ef-border)] object-cover"
                    />
                  )}
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-sm font-medium text-[var(--ef-ink)]">
                      {selectedFile.name}
                    </p>
                    <p className="mt-0.5 font-mono text-xs text-[var(--ef-muted)]">
                      {formatBytes(selectedFile.size)} ·{' '}
                      {uploading
                        ? 'Uploading...'
                        : uploadedArtifact
                          ? `Artifact #${shortId(uploadedArtifact.id)} (${uploadedArtifact.content_type})`
                          : 'Upload failed'}
                    </p>
                  </div>
                  <span className="font-mono text-xs text-[var(--ef-accent)]">Replace</span>
                </div>
              ) : (
                <div className="flex flex-col items-center py-4 text-center">
                  <Upload className="h-6 w-6 text-[var(--ef-muted)]" />
                  <p className="mt-2 text-sm font-medium text-[var(--ef-ink)]">
                    Drop a file here, or click to browse
                  </p>
                  <p className="mt-1 font-mono text-xs text-[var(--ef-muted)]">
                    Accepted: {currentOpMeta.accept === '*/*' ? 'Any file up to 25 MB' : 'JPEG, PNG up to 25 MB'}
                  </p>
                </div>
              )}
            </div>
          </div>

          {/* Step 3: Tailored Operation Parameters */}
          <div className="space-y-4">
            <span className="block font-mono text-xs uppercase tracking-[0.1em] text-[var(--ef-muted)]">
              Step 3 · Configure Parameters
            </span>

            <div className="rounded-2xl border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] p-5 space-y-4">
              {operation === 'image.resize' && (
                <>
                  <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                    <label className="block space-y-1.5">
                      <span className="text-xs font-medium text-[var(--ef-ink-secondary)]">
                        Target Width (px)
                      </span>
                      <input
                        type="number"
                        min={0}
                        max={10000}
                        value={width}
                        onChange={(e) => setWidth(Number(e.target.value))}
                        className="w-full rounded-lg border border-[var(--ef-border)] bg-[var(--ef-bg)] px-3 py-2 font-mono text-sm text-[var(--ef-ink)]"
                      />
                    </label>
                    <label className="block space-y-1.5">
                      <span className="text-xs font-medium text-[var(--ef-ink-secondary)]">
                        Target Height (px, 0 = auto)
                      </span>
                      <input
                        type="number"
                        min={0}
                        max={10000}
                        value={height}
                        onChange={(e) => setHeight(Number(e.target.value))}
                        className="w-full rounded-lg border border-[var(--ef-border)] bg-[var(--ef-bg)] px-3 py-2 font-mono text-sm text-[var(--ef-ink)]"
                      />
                    </label>
                  </div>

                  <div className="flex flex-wrap items-center justify-between gap-4 pt-1">
                    <label className="inline-flex items-center gap-2.5 text-sm text-[var(--ef-ink)]">
                      <input
                        type="checkbox"
                        checked={preserveAspect}
                        onChange={(e) => setPreserveAspect(e.target.checked)}
                        className="h-4 w-4 accent-[var(--ef-accent)]"
                      />
                      Preserve aspect ratio
                    </label>

                    <label className="flex items-center gap-3 text-xs text-[var(--ef-muted)]">
                      <span>JPEG Quality: {resizeQuality}</span>
                      <input
                        type="range"
                        min={10}
                        max={100}
                        value={resizeQuality}
                        onChange={(e) => setResizeQuality(Number(e.target.value))}
                        className="accent-[var(--ef-accent)]"
                      />
                    </label>
                  </div>
                </>
              )}

              {operation === 'image.convert' && (
                <>
                  <div className="space-y-1.5">
                    <span className="text-xs font-medium text-[var(--ef-ink-secondary)]">
                      Target Format
                    </span>
                    <div className="flex gap-3">
                      {(['jpeg', 'png'] as const).map((fmt) => (
                        <button
                          key={fmt}
                          type="button"
                          onClick={() => setTargetFormat(fmt)}
                          className={`rounded-full px-4 py-1.5 font-mono text-xs uppercase ${
                            targetFormat === fmt
                              ? 'bg-[var(--ef-ink)] text-[var(--ef-bg)]'
                              : 'border border-[var(--ef-border)] text-[var(--ef-muted)]'
                          }`}
                        >
                          {fmt}
                        </button>
                      ))}
                    </div>
                  </div>

                  {targetFormat === 'jpeg' && (
                    <div className="grid grid-cols-1 gap-4 pt-1 sm:grid-cols-2">
                      <label className="block space-y-1.5">
                        <span className="text-xs font-medium text-[var(--ef-ink-secondary)]">
                          JPEG Quality ({convertQuality})
                        </span>
                        <input
                          type="range"
                          min={1}
                          max={100}
                          value={convertQuality}
                          onChange={(e) => setConvertQuality(Number(e.target.value))}
                          className="w-full accent-[var(--ef-accent)]"
                        />
                      </label>
                      <label className="block space-y-1.5">
                        <span className="text-xs font-medium text-[var(--ef-ink-secondary)]">
                          Alpha Matte Background
                        </span>
                        <div className="flex items-center gap-2">
                          <input
                            type="color"
                            value={matteColor}
                            onChange={(e) => setMatteColor(e.target.value)}
                            className="h-9 w-11 cursor-pointer rounded border border-[var(--ef-border)] bg-transparent"
                          />
                          <input
                            type="text"
                            value={matteColor}
                            onChange={(e) => setMatteColor(e.target.value)}
                            className="w-full rounded-lg border border-[var(--ef-border)] bg-[var(--ef-bg)] px-3 py-1.5 font-mono text-xs"
                          />
                        </div>
                      </label>
                    </div>
                  )}
                </>
              )}

              {operation === 'image.compress' && (
                <label className="block space-y-1.5">
                  <span className="text-xs font-medium text-[var(--ef-ink-secondary)]">
                    Target JPEG Quality ({compressQuality})
                  </span>
                  <input
                    type="range"
                    min={10}
                    max={100}
                    value={compressQuality}
                    onChange={(e) => setCompressQuality(Number(e.target.value))}
                    className="w-full accent-[var(--ef-accent)]"
                  />
                </label>
              )}

              {operation === 'csv.analyze' && (
                <label className="inline-flex items-center gap-2.5 text-sm text-[var(--ef-ink)]">
                  <input
                    type="checkbox"
                    checked={csvHasHeader}
                    onChange={(e) => setCsvHasHeader(e.target.checked)}
                    className="h-4 w-4 accent-[var(--ef-accent)]"
                  />
                  First row contains column headers
                </label>
              )}

              {operation === 'image.thumbnail' && (
                <label className="block space-y-1.5">
                  <span className="text-xs font-medium text-[var(--ef-ink-secondary)]">
                    Square Bounding Box ({thumbSize}px) · Rust Worker
                  </span>
                  <input
                    type="range"
                    min={64}
                    max={512}
                    step={32}
                    value={thumbSize}
                    onChange={(e) => setThumbSize(Number(e.target.value))}
                    className="w-full accent-[var(--ef-accent)]"
                  />
                </label>
              )}

              {operation === 'file.blake3' && (
                <p className="text-sm text-[var(--ef-ink-secondary)]">
                  Streams the uploaded file in 64 KB chunks through{' '}
                  <code className="font-mono text-[var(--ef-ink)]">BLAKE3</code> on the Rust worker
                  runtime.
                </p>
              )}

              {operation === 'file.checksum' && (
                <p className="text-sm text-[var(--ef-ink-secondary)]">
                  Streams the uploaded file in 64 KB chunks through{' '}
                  <code className="font-mono text-[var(--ef-ink)]">SHA-256</code> with constant
                  memory usage.
                </p>
              )}

              {/* Execution Runtime Selector */}
              <div className="space-y-1.5 border-t border-[var(--ef-border)] pt-4">
                <span className="font-mono text-[11px] uppercase tracking-[0.08em] text-[var(--ef-muted)]">
                  Execution Runtime
                </span>
                <div className="grid grid-cols-3 gap-2">
                  {(['auto', 'go', 'rust'] as const).map((rt) => {
                    const supported = rt === 'auto' || currentOpMeta.runtimes.includes(rt);
                    const active = requestedRuntime === rt;
                    return (
                      <button
                        key={rt}
                        type="button"
                        disabled={!supported}
                        onClick={() => setRequestedRuntime(rt)}
                        className={`rounded-full py-1.5 font-mono text-xs uppercase transition-colors ${
                          active
                            ? 'bg-[var(--ef-ink)] text-[var(--ef-bg)]'
                            : 'border border-[var(--ef-border)] text-[var(--ef-muted)] hover:text-[var(--ef-ink)]'
                        } disabled:cursor-not-allowed disabled:opacity-35`}
                      >
                        {rt === 'auto' ? 'Auto' : rt}
                      </button>
                    );
                  })}
                </div>
                <p className="font-mono text-[11px] text-[var(--ef-muted)]">
                  Supported by: {currentOpMeta.runtimes.join(' & ')}
                </p>
              </div>

              {/* Priority & Execution Timeout */}
              <div className="grid grid-cols-1 gap-4 border-t border-[var(--ef-border)] pt-4 sm:grid-cols-2">
                <div className="space-y-1.5">
                  <span className="font-mono text-[11px] uppercase tracking-[0.08em] text-[var(--ef-muted)]">
                    Priority Lane
                  </span>
                  <div className="grid grid-cols-4 gap-1.5">
                    {(['low', 'normal', 'high', 'critical'] as const).map((p) => (
                      <button
                        key={p}
                        type="button"
                        onClick={() => setPriority(p)}
                        className={`rounded-full py-1 font-mono text-[10px] uppercase ${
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
                <label className="block space-y-1">
                  <span className="font-mono text-[11px] uppercase tracking-[0.08em] text-[var(--ef-muted)]">
                    Timeout (seconds)
                  </span>
                  <input
                    type="number"
                    min={5}
                    max={3600}
                    value={timeoutSec}
                    onChange={(e) => setTimeoutSec(Number(e.target.value))}
                    className="w-full rounded-lg border border-[var(--ef-border)] bg-[var(--ef-bg)] px-3 py-1.5 font-mono text-xs text-[var(--ef-ink)]"
                  />
                </label>
              </div>

              {/* Optional Idempotency Key + Advanced JSON */}
              <div className="border-t border-[var(--ef-border)] pt-4 space-y-3">
                <label className="block space-y-1">
                  <span className="font-mono text-[11px] uppercase tracking-[0.08em] text-[var(--ef-muted)]">
                    Optional Idempotency-Key
                  </span>
                  <input
                    type="text"
                    value={idempotencyKey}
                    onChange={(e) => setIdempotencyKey(e.target.value)}
                    placeholder="e.g. hero-resize-v1 (prevents duplicate submissions)"
                    className="w-full rounded-lg border border-[var(--ef-border)] bg-[var(--ef-bg)] px-3 py-2 font-mono text-xs text-[var(--ef-ink)] placeholder:text-[var(--ef-muted)]"
                  />
                </label>

                <button
                  type="button"
                  onClick={() => setShowJson((v) => !v)}
                  className="inline-flex items-center gap-1.5 font-mono text-xs text-[var(--ef-muted)] hover:text-[var(--ef-ink)]"
                >
                  {showJson ? <ChevronUp className="h-3.5 w-3.5" /> : <ChevronDown className="h-3.5 w-3.5" />}
                  {showJson ? 'Hide' : 'Inspect'} advanced JSON payload
                </button>

                {showJson && (
                  <pre className="overflow-x-auto rounded-lg bg-[var(--ef-surface)] p-3 font-mono text-xs text-[var(--ef-ink)]">
                    {JSON.stringify(
                      {
                        type: operation,
                        input_artifact_id: uploadedArtifact?.id ?? '<upload-file-first>',
                        payload,
                      },
                      null,
                      2,
                    )}
                  </pre>
                )}
              </div>
            </div>
          </div>

          {errorMessage && (
            <div
              role="alert"
              className="rounded-xl border border-[var(--ef-danger)] bg-[var(--ef-danger-soft)] px-4 py-3 text-sm text-[var(--ef-danger)]"
            >
              {errorMessage}
            </div>
          )}

          {/* Step 4: Submit */}
          <div className="flex items-center gap-4">
            <button
              type="submit"
              disabled={submitting || uploading || !uploadedArtifact}
              className="inline-flex items-center gap-2 rounded-full bg-[var(--ef-accent)] px-6 py-3 text-sm font-medium text-white transition-colors hover:bg-[var(--ef-accent-hover)] disabled:cursor-not-allowed disabled:opacity-50"
            >
              {submitting ? 'Submitting...' : 'Submit Job to Queue'}
              <ArrowRight className="h-4 w-4" />
            </button>
            <span className="font-mono text-xs text-[var(--ef-muted)]">
              Returns HTTP 202 Accepted
            </span>
          </div>
        </form>

        {/* Right: Step 5 — Live Execution Observer & Result */}
        <aside className="lg:col-span-5">
          <div className="sticky top-24 rounded-2xl border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] p-6 space-y-5">
            <div className="flex items-center justify-between">
              <span className="font-mono text-xs uppercase tracking-[0.1em] text-[var(--ef-muted)]">
                Step 5 · Live Execution
              </span>
              {activeJob && <StatusPill status={activeJob.status} />}
            </div>

            {!activeJob ? (
              <div className="py-12 text-center">
                <p className="font-editorial text-2xl text-[var(--ef-ink)]">
                  Ready for dispatch.
                </p>
                <p className="mt-1.5 text-sm text-[var(--ef-muted)]">
                  Once submitted, live events from PostgreSQL &amp; RabbitMQ will stream here.
                </p>
              </div>
            ) : (
              <motion.div
                initial={{ opacity: 0 }}
                animate={{ opacity: 1 }}
                className="space-y-5"
              >
                <div className="flex items-baseline justify-between border-b border-[var(--ef-border)] pb-3">
                  <div>
                    <p className="font-mono text-xs text-[var(--ef-muted)]">Job ID</p>
                    <p className="font-mono text-sm text-[var(--ef-ink)]">{shortId(activeJob.id)}</p>
                  </div>
                  <div className="text-right">
                    <p className="font-mono text-xs text-[var(--ef-muted)]">
                      {activeJob.execution_ms != null ? 'Execution' : 'Elapsed'}
                    </p>
                    <p className="font-mono text-sm text-[var(--ef-ink)]">
                      {activeJob.execution_ms != null
                        ? formatDurationMs(activeJob.execution_ms)
                        : formatDurationMs(elapsedMs)}
                    </p>
                  </div>
                </div>

                {/* Output: Image Side-by-Side Preview */}
                {activeJob.status === 'succeeded' &&
                  activeJob.output_artifact_id &&
                  activeJob.type !== 'file.checksum' && (
                    <div className="space-y-3">
                      <div className="grid grid-cols-2 gap-3">
                        {activeJob.input_artifact_id && (
                          <figure className="space-y-1">
                            <img
                              src={artifactDownloadUrl(activeJob.input_artifact_id, true)}
                              alt="Original input"
                              className="h-32 w-full rounded-lg border border-[var(--ef-border)] object-contain bg-[var(--ef-bg)]"
                            />
                            <figcaption className="font-mono text-[11px] text-[var(--ef-muted)]">
                              Original · {formatBytes(activeJob.input_artifact?.byte_size)}
                            </figcaption>
                          </figure>
                        )}
                        <figure className="space-y-1">
                          <img
                            src={artifactDownloadUrl(activeJob.output_artifact_id, true)}
                            alt="Processed output"
                            className="h-32 w-full rounded-lg border border-[var(--ef-sage)] object-contain bg-[var(--ef-bg)]"
                          />
                          <figcaption className="font-mono text-[11px] text-[var(--ef-sage)]">
                            Processed · {formatBytes(activeJob.output_artifact?.byte_size)}
                          </figcaption>
                        </figure>
                      </div>

                      <a
                        href={artifactDownloadUrl(activeJob.output_artifact_id)}
                        className="flex w-full items-center justify-center gap-2 rounded-full bg-[var(--ef-sage)] px-4 py-2.5 text-xs font-medium text-white hover:opacity-95"
                      >
                        <Download className="h-3.5 w-3.5" />
                        Download {activeJob.output_artifact?.original_filename || 'result'}
                      </a>
                    </div>
                  )}

                {/* Output: Readable SHA-256 Checksum */}
                {activeJob.status === 'succeeded' && checksumValue && (
                  <div className="space-y-2 rounded-xl border border-[var(--ef-sage)] bg-[var(--ef-sage-soft)] p-4">
                    <div className="flex items-center justify-between">
                      <span className="font-mono text-[11px] uppercase tracking-[0.08em] text-[var(--ef-sage)]">
                        SHA-256 Digest
                      </span>
                      <button
                        type="button"
                        onClick={handleCopyChecksum}
                        className="inline-flex items-center gap-1 font-mono text-xs text-[var(--ef-ink)]"
                      >
                        {copiedHash ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
                        {copiedHash ? 'Copied' : 'Copy'}
                      </button>
                    </div>
                    <p className="break-all font-mono text-xs leading-relaxed text-[var(--ef-ink)]">
                      {checksumValue}
                    </p>
                  </div>
                )}

                {activeJob.status === 'failed' && (
                  <div className="rounded-xl border border-[var(--ef-danger)] bg-[var(--ef-danger-soft)] p-3.5 text-xs text-[var(--ef-danger)]">
                    <p className="font-mono font-medium">{activeJob.error_code}</p>
                    <p className="mt-1">{activeJob.error_message}</p>
                  </div>
                )}

                {/* Event Stream Mini Timeline */}
                <div className="space-y-2">
                  <p className="font-mono text-[11px] uppercase tracking-[0.08em] text-[var(--ef-muted)]">
                    Execution Events
                  </p>
                  <ol className="space-y-2 border-l border-[var(--ef-border)] pl-3">
                    {(activeEventsQuery.data ?? []).map((ev) => (
                      <li key={ev.seq} className="text-xs">
                        <div className="flex items-center justify-between gap-2">
                          <span className="font-mono font-medium text-[var(--ef-ink)]">
                            {ev.event_type}
                          </span>
                          <span className="font-mono text-[10px] text-[var(--ef-muted)]">
                            {formatTimestamp(ev.created_at)}
                          </span>
                        </div>
                        <p className="text-[var(--ef-muted)]">{ev.message}</p>
                      </li>
                    ))}
                  </ol>
                </div>

                <Link
                  to={`/jobs/${activeJob.id}`}
                  className="inline-flex items-center gap-1.5 text-xs font-medium text-[var(--ef-accent)] hover:underline"
                >
                  Open full job inspection
                  <ArrowRight className="h-3.5 w-3.5" />
                </Link>
              </motion.div>
            )}
          </div>
        </aside>
      </div>
    </div>
  );
}
