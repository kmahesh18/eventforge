import type {
  Artifact,
  Batch,
  BenchmarkRun,
  DeadLetter,
  Job,
  JobEvent,
  JobPriority,
  JobRuntime,
  JobTypeSpec,
  ListJobsResponse,
  QueueStats,
  RetryPolicy,
  Statistics,
  WorkerInfo,
} from './types';

function resolveDefaultApiBaseUrl(): string {
  if (typeof window !== 'undefined' && window.location?.hostname) {
    const host = window.location.hostname;
    if (host === 'localhost' || host === '127.0.0.1') {
      return `http://${host}:8080`;
    }
  }
  return 'http://127.0.0.1:8080';
}

export const API_BASE_URL = (
  import.meta.env.VITE_API_BASE_URL || resolveDefaultApiBaseUrl()
).replace(/\/$/, '');

export class ApiError extends Error {
  status: number;
  code: string;

  constructor(status: number, code: string, message: string) {
    super(message);
    this.status = status;
    this.code = code;
  }
}

import { getAuthHeaders } from './auth';

export async function apiFetch<T>(path: string, init?: RequestInit): Promise<T> {
  return request<T>(path, init);
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const headers: Record<string, string> = {
    ...getAuthHeaders(),
    ...((init?.headers as Record<string, string>) ?? {}),
  };
  const res = await fetch(`${API_BASE_URL}${path}`, {
    ...init,
    credentials: 'include',
    headers,
  });
  if (!res.ok) {
    let code = 'HTTP_ERROR';
    let message = `Request failed with status ${res.status}`;
    try {
      const body = await res.json();
      if (body?.error) {
        code = body.error.code || code;
        message = body.error.message || message;
      }
    } catch {
      // Ignore non-JSON error responses
    }
    throw new ApiError(res.status, code, message);
  }
  return res.json() as Promise<T>;
}

export function artifactDownloadUrl(artifactId: string, inline = false): string {
  return `${API_BASE_URL}/api/v1/artifacts/${artifactId}/download${inline ? '?inline=1' : ''}`;
}

export function batchDownloadZipUrl(batchId: string): string {
  return `${API_BASE_URL}/api/v1/batches/${batchId}/download`;
}

export async function listJobTypes(): Promise<JobTypeSpec[]> {
  const res = await request<{ items: JobTypeSpec[] }>('/api/v1/job-types');
  return res.items;
}

export async function uploadArtifact(file: File): Promise<Artifact> {
  const form = new FormData();
  form.append('file', file);
  return request<Artifact>('/api/v1/artifacts', {
    method: 'POST',
    body: form,
  });
}

export interface CreateJobRequest {
  type: string;
  input_artifact_id?: string;
  payload: Record<string, unknown>;
  priority?: JobPriority;
  requested_runtime?: JobRuntime;
  timeout_seconds?: number;
  retry_policy?: Partial<RetryPolicy>;
  idempotency_key?: string;
}

export async function createJob(body: CreateJobRequest): Promise<Job> {
  const headers: Record<string, string> = { 'Content-Type': 'application/json' };
  if (body.idempotency_key) headers['Idempotency-Key'] = body.idempotency_key;
  return request<Job>('/api/v1/jobs', {
    method: 'POST',
    headers,
    body: JSON.stringify(body),
  });
}

export async function runDemoJob(): Promise<Job> {
  return request<Job>('/api/v1/demo', { method: 'POST' });
}

export interface ListJobsParams {
  status?: string;
  type?: string;
  priority?: string;
  batch_id?: string;
  q?: string;
  sort?: string;
  order?: 'asc' | 'desc';
  limit?: number;
  offset?: number;
}

export async function listJobs(params: ListJobsParams = {}): Promise<ListJobsResponse> {
  const qs = new URLSearchParams();
  if (params.status) qs.set('status', params.status);
  if (params.type) qs.set('type', params.type);
  if (params.priority) qs.set('priority', params.priority);
  if (params.batch_id) qs.set('batch_id', params.batch_id);
  if (params.q) qs.set('q', params.q);
  if (params.sort) qs.set('sort', params.sort);
  if (params.order) qs.set('order', params.order);
  if (params.limit != null) qs.set('limit', String(params.limit));
  if (params.offset != null) qs.set('offset', String(params.offset));
  const query = qs.toString();
  return request<ListJobsResponse>(`/api/v1/jobs${query ? `?${query}` : ''}`);
}

export async function getJob(id: string): Promise<Job> {
  return request<Job>(`/api/v1/jobs/${id}`);
}

export async function listJobEvents(id: string): Promise<JobEvent[]> {
  const res = await request<{ items: JobEvent[] }>(`/api/v1/jobs/${id}/events`);
  return res.items;
}

export async function cancelJob(id: string): Promise<Job> {
  return request<Job>(`/api/v1/jobs/${id}/cancel`, { method: 'POST' });
}

export async function retryJob(id: string): Promise<Job> {
  return request<Job>(`/api/v1/jobs/${id}/retry`, { method: 'POST' });
}

// --- Batches ---

export interface CreateBatchRequest {
  name?: string;
  type: string;
  priority?: JobPriority;
  requested_runtime?: JobRuntime;
  payload: Record<string, unknown>;
  input_artifact_ids: string[];
  timeout_seconds?: number;
  idempotency_key?: string;
}

export async function createBatch(body: CreateBatchRequest): Promise<Batch> {
  const headers: Record<string, string> = { 'Content-Type': 'application/json' };
  if (body.idempotency_key) headers['Idempotency-Key'] = body.idempotency_key;
  return request<Batch>('/api/v1/batches', {
    method: 'POST',
    headers,
    body: JSON.stringify(body),
  });
}

export async function listBatches(limit = 20, offset = 0): Promise<{ items: Batch[]; total: number }> {
  return request<{ items: Batch[]; total: number }>(`/api/v1/batches?limit=${limit}&offset=${offset}`);
}

export async function getBatch(id: string): Promise<Batch> {
  return request<Batch>(`/api/v1/batches/${id}`);
}

export async function cancelBatch(id: string): Promise<{ batch: Batch; cancelled_jobs: number }> {
  return request<{ batch: Batch; cancelled_jobs: number }>(`/api/v1/batches/${id}/cancel`, { method: 'POST' });
}

export async function retryBatchFailed(id: string): Promise<{ batch: Batch; retried_jobs: number }> {
  return request<{ batch: Batch; retried_jobs: number }>(`/api/v1/batches/${id}/retry-failed`, { method: 'POST' });
}

// --- Dead Letters ---

export interface ListDeadLettersParams {
  failure_class?: string;
  job_type?: string;
  only_unreplayed?: boolean;
  limit?: number;
  offset?: number;
}

export async function listDeadLetters(
  params: ListDeadLettersParams = {},
): Promise<{ items: DeadLetter[]; total: number }> {
  const qs = new URLSearchParams();
  if (params.failure_class) qs.set('failure_class', params.failure_class);
  if (params.job_type) qs.set('job_type', params.job_type);
  if (params.only_unreplayed) qs.set('only_unreplayed', 'true');
  if (params.limit != null) qs.set('limit', String(params.limit));
  if (params.offset != null) qs.set('offset', String(params.offset));
  const query = qs.toString();
  return request<{ items: DeadLetter[]; total: number }>(`/api/v1/dead-letters${query ? `?${query}` : ''}`);
}

export async function replayDeadLetter(id: string): Promise<Job> {
  return request<Job>(`/api/v1/dead-letters/${id}/replay`, { method: 'POST' });
}

export async function replayDeadLetterBatch(ids: string[]): Promise<{
  results: Array<{ dead_letter_id: string; job?: Job; error?: string }>;
}> {
  return request('/api/v1/dead-letters/replay-batch', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ ids }),
  });
}

// --- Performance Lab Benchmarks ---

export interface RunBenchmarkRequest {
  operation: string;
  runtime: 'go' | 'rust';
  job_count: number;
  warmup_count?: number;
  input_artifact_id?: string;
  payload?: Record<string, unknown>;
}

export async function listBenchmarks(): Promise<BenchmarkRun[]> {
  const res = await request<{ items: BenchmarkRun[] }>('/api/v1/benchmarks');
  return res.items;
}

export async function runBenchmark(body: RunBenchmarkRequest): Promise<BenchmarkRun> {
  return request<BenchmarkRun>('/api/v1/benchmarks/run', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
}

export async function listWorkers(): Promise<WorkerInfo[]> {
  const res = await request<{ items: WorkerInfo[] }>('/api/v1/workers');
  return res.items;
}

export async function getQueues(): Promise<QueueStats[]> {
  const res = await request<{ items: QueueStats[] }>('/api/v1/queues');
  return res.items;
}

export async function getStatistics(): Promise<Statistics> {
  return request<Statistics>('/api/v1/statistics');
}
