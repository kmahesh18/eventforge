import type { JobStatus } from './types';

export function formatBytes(bytes: number | null | undefined): string {
  if (bytes == null || Number.isNaN(bytes)) return '—';
  if (bytes < 1024) return `${bytes} B`;
  const units = ['KB', 'MB', 'GB'];
  let val = bytes / 1024;
  let idx = 0;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx++;
  }
  return `${val.toFixed(val < 10 ? 2 : 1)} ${units[idx]}`;
}

export function formatDurationMs(ms: number | null | undefined): string {
  if (ms == null || Number.isNaN(ms)) return '—';
  if (ms < 1000) return `${Math.round(ms)} ms`;
  if (ms < 60_000) return `${(ms / 1000).toFixed(2)} s`;
  const mins = Math.floor(ms / 60_000);
  const secs = Math.round((ms % 60_000) / 1000);
  return `${mins}m ${secs}s`;
}

export function formatUptime(seconds: number): string {
  if (seconds <= 0) return 'Offline';
  if (seconds < 60) return `${seconds}s`;
  if (seconds < 3600) return `${Math.floor(seconds / 60)}m ${seconds % 60}s`;
  const h = Math.floor(seconds / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  return `${h}h ${m}m`;
}

export function formatRelativeTime(iso: string | null | undefined): string {
  if (!iso) return '—';
  const diffSec = Math.round((Date.now() - new Date(iso).getTime()) / 1000);
  if (diffSec < 0) return `in ${Math.abs(diffSec)}s`;
  if (diffSec < 5) return 'just now';
  if (diffSec < 60) return `${diffSec}s ago`;
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)}m ago`;
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)}h ago`;
  return new Date(iso).toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
}

export function formatTimestamp(iso: string | null | undefined): string {
  if (!iso) return '—';
  return new Date(iso).toLocaleTimeString(undefined, {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  });
}

export function shortId(id: string): string {
  return id.slice(0, 8);
}

export function jobTypeLabel(type: string): string {
  switch (type) {
    case 'image.resize':
      return 'Image Resize';
    case 'image.convert':
      return 'Image Conversion';
    case 'image.compress':
      return 'Image Compress';
    case 'file.checksum':
      return 'File Checksum';
    case 'csv.analyze':
      return 'CSV Analyze';
    case 'archive.zip':
      return 'Archive ZIP';
    case 'debug.chaos':
      return 'Failure Lab';
    default:
      return type;
  }
}

export function statusColorVar(status: JobStatus): { dot: string; text: string; bg: string } {
  switch (status) {
    case 'succeeded':
      return { dot: 'var(--ef-sage)', text: 'var(--ef-sage)', bg: 'var(--ef-sage-soft)' };
    case 'running':
      return { dot: 'var(--ef-accent)', text: 'var(--ef-accent)', bg: 'var(--ef-accent-soft)' };
    case 'retry_wait':
    case 'queued':
    case 'pending':
      return { dot: 'var(--ef-amber)', text: 'var(--ef-amber)', bg: 'var(--ef-amber-soft)' };
    case 'failed':
    case 'dead_lettered':
      return { dot: 'var(--ef-danger)', text: 'var(--ef-danger)', bg: 'var(--ef-danger-soft)' };
    case 'cancelled':
    default:
      return { dot: 'var(--ef-muted)', text: 'var(--ef-muted)', bg: 'var(--ef-surface)' };
  }
}
