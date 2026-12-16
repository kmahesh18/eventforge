import { createHmac, timingSafeEqual } from 'node:crypto';
import { readFile, writeFile } from 'node:fs/promises';
import { basename } from 'node:path';

export interface EventForgeOptions {
  apiKey?: string;
  baseUrl?: string;
  projectId?: string;
}

export interface JobRecord {
  id: string;
  type: string;
  status: string;
  requested_runtime?: string;
  executed_runtime?: string | null;
  output_artifact_id?: string | null;
  result?: Record<string, unknown> | null;
  error_message?: string | null;
}

export interface ArtifactRecord {
  id: string;
  original_filename: string;
  content_type: string;
  byte_size: number;
  sha256: string;
}

export class EventForgeApiError extends Error {
  readonly status: number;
  readonly code: string;

  constructor(status: number, code: string, message: string) {
    super(message);
    this.status = status;
    this.code = code;
  }
}

export function verifyWebhookSignature(
  secret: string,
  signatureHeader: string,
  payload: Buffer | string,
): boolean {
  let ts = '';
  let sig = '';
  for (const part of signatureHeader.split(',')) {
    const [k, v] = part.trim().split('=');
    if (k === 't') ts = v ?? '';
    if (k === 'v1') sig = v ?? '';
  }
  if (!ts || !sig) return false;
  const bodyBuf = typeof payload === 'string' ? Buffer.from(payload, 'utf8') : payload;
  const expected = createHmac('sha256', secret)
    .update(`${ts}.`)
    .update(bodyBuf)
    .digest('hex');
  if (expected.length !== sig.length) return false;
  return timingSafeEqual(Buffer.from(expected, 'utf8'), Buffer.from(sig, 'utf8'));
}

export class EventForgeClient {
  private readonly apiKey: string;
  private readonly baseUrl: string;
  private readonly projectId?: string;

  constructor(opts: EventForgeOptions = {}) {
    this.apiKey = opts.apiKey ?? process.env.EVENTFORGE_API_KEY ?? '';
    this.baseUrl = (opts.baseUrl ?? process.env.EVENTFORGE_API_URL ?? 'http://127.0.0.1:8080').replace(/\/$/, '');
    this.projectId = opts.projectId ?? process.env.EVENTFORGE_PROJECT_ID;
  }

  private headers(extra: Record<string, string> = {}): Record<string, string> {
    const h: Record<string, string> = { ...extra };
    if (this.apiKey) h['Authorization'] = `Bearer ${this.apiKey}`;
    if (this.projectId) h['X-Project-ID'] = this.projectId;
    return h;
  }

  private async request<T>(path: string, init: RequestInit = {}): Promise<T> {
    const res = await fetch(`${this.baseUrl}${path}`, {
      ...init,
      headers: this.headers((init.headers as Record<string, string>) ?? {}),
    });
    if (!res.ok) {
      let code = 'HTTP_ERROR';
      let msg = `HTTP ${res.status}`;
      try {
        const parsed = (await res.json()) as { error?: { code?: string; message?: string } };
        if (parsed.error?.code) code = parsed.error.code;
        if (parsed.error?.message) msg = parsed.error.message;
      } catch {
        // ignore non-json error
      }
      throw new EventForgeApiError(res.status, code, msg);
    }
    return (await res.json()) as T;
  }

  async uploadArtifact(filePath: string, signal?: AbortSignal): Promise<ArtifactRecord> {
    const data = await readFile(filePath);
    const form = new FormData();
    form.append('file', new Blob([data]), basename(filePath));
    return this.request<ArtifactRecord>('/api/v1/artifacts', {
      method: 'POST',
      body: form,
      signal,
    });
  }

  async downloadArtifact(artifactId: string, destPath: string, signal?: AbortSignal): Promise<void> {
    const res = await fetch(`${this.baseUrl}/api/v1/artifacts/${artifactId}/download`, {
      headers: this.headers(),
      signal,
    });
    if (!res.ok) throw new EventForgeApiError(res.status, 'DOWNLOAD_FAILED', `HTTP ${res.status}`);
    const arr = new Uint8Array(await res.arrayBuffer());
    await writeFile(destPath, arr);
  }

  async submitJob(params: {
    type: string;
    inputArtifactId?: string;
    runtime?: 'auto' | 'go' | 'rust';
    priority?: 'low' | 'normal' | 'high' | 'critical';
    payload?: Record<string, unknown>;
    idempotencyKey?: string;
    signal?: AbortSignal;
  }): Promise<JobRecord> {
    return this.request<JobRecord>('/api/v1/jobs', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        type: params.type,
        input_artifact_id: params.inputArtifactId,
        requested_runtime: params.runtime ?? 'auto',
        priority: params.priority ?? 'normal',
        payload: params.payload ?? {},
        idempotency_key: params.idempotencyKey,
      }),
      signal: params.signal,
    });
  }

  async getJob(jobId: string, signal?: AbortSignal): Promise<JobRecord> {
    return this.request<JobRecord>(`/api/v1/jobs/${jobId}`, { signal });
  }

  async waitForJob(jobId: string, timeoutMs = 60_000, pollMs = 300, signal?: AbortSignal): Promise<JobRecord> {
    const deadline = Date.now() + timeoutMs;
    while (Date.now() < deadline) {
      if (signal?.aborted) throw new Error('aborted');
      const job = await this.getJob(jobId, signal);
      if (['succeeded', 'failed', 'dead_lettered', 'cancelled'].includes(job.status)) {
        return job;
      }
      await new Promise((r) => setTimeout(r, pollMs));
    }
    throw new Error(`Timed out waiting for job ${jobId}`);
  }

  async listWorkflows(signal?: AbortSignal): Promise<Array<Record<string, unknown>>> {
    const res = await this.request<{ items: Array<Record<string, unknown>> }>('/api/v1/workflows', { signal });
    return res.items;
  }

  async runWorkflow(workflowId: string, inputArtifactId?: string, signal?: AbortSignal): Promise<Record<string, unknown>> {
    return this.request<Record<string, unknown>>(`/api/v1/workflows/${workflowId}/runs`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(inputArtifactId ? { input_artifact_id: inputArtifactId } : {}),
      signal,
    });
  }
}
