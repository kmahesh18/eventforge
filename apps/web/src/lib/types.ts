export type JobStatus =
  | 'pending'
  | 'queued'
  | 'running'
  | 'retry_wait'
  | 'succeeded'
  | 'failed'
  | 'cancelled'
  | 'dead_lettered';

export type JobPriority = 'low' | 'normal' | 'high' | 'critical';
export type JobRuntime = 'auto' | 'go' | 'rust';

export interface RetryPolicy {
  max_attempts: number;
  initial_delay_ms: number;
  max_delay_ms: number;
  backoff_multiplier: number;
}

export interface JobAttempt {
  id: string;
  job_id: string;
  attempt_number: number;
  worker_id?: string | null;
  status: string;
  error_code?: string | null;
  error_message?: string | null;
  started_at: string;
  finished_at?: string | null;
  duration_ms?: number | null;
}

export interface Artifact {
  id: string;
  original_filename: string;
  content_type: string;
  byte_size: number;
  sha256: string;
  kind: 'input' | 'output';
  metadata: Record<string, unknown>;
  download_url: string;
  created_at: string;
  expires_at?: string | null;
}

export interface Job {
  id: string;
  type: string;
  status: JobStatus;
  priority: number;
  priority_label?: JobPriority;
  requested_runtime?: JobRuntime;
  executed_runtime?: 'go' | 'rust' | null;
  batch_id?: string | null;
  payload: Record<string, unknown>;
  result?: Record<string, unknown> | null;
  input_artifact_id?: string | null;
  output_artifact_id?: string | null;
  attempt_count: number;
  max_attempts: number;
  attempt_generation?: number;
  retry_policy?: RetryPolicy;
  next_retry_at?: string | null;
  timeout_seconds?: number;
  assigned_worker?: string | null;
  failure_class?: string | null;
  error_code?: string | null;
  error_message?: string | null;
  dead_lettered_at?: string | null;
  replayed_from_job_id?: string | null;
  idempotency_key?: string | null;
  created_at: string;
  queued_at?: string | null;
  started_at?: string | null;
  completed_at?: string | null;
  updated_at: string;
  queue_wait_ms?: number | null;
  execution_ms?: number | null;
  input_artifact?: Artifact | null;
  output_artifact?: Artifact | null;
  attempts?: JobAttempt[];
}

export interface BatchProgress {
  total: number;
  pending: number;
  queued: number;
  waiting: number;
  running: number;
  retrying: number;
  succeeded: number;
  failed: number;
  dead_lettered: number;
  cancelled: number;
  completed: number;
  percent_complete: number;
}

export interface Batch {
  id: string;
  name: string;
  type: string;
  priority: number;
  priority_label: JobPriority;
  requested_runtime?: JobRuntime;
  payload: Record<string, unknown>;
  status: 'pending' | 'running' | 'completed' | 'partial_failure' | 'failed' | 'cancelled';
  total_jobs: number;
  idempotency_key?: string | null;
  progress: BatchProgress;
  created_at: string;
  completed_at?: string | null;
  updated_at: string;
  jobs?: Job[];
}

export interface DeadLetter {
  id: string;
  job_id: string;
  job_type: string;
  failure_class: string;
  error_code?: string | null;
  error_message?: string | null;
  attempt_count: number;
  payload: Record<string, unknown>;
  input_artifact_id?: string | null;
  replayed_job_id?: string | null;
  replayed_at?: string | null;
  dead_lettered_at: string;
}

export interface JobEvent {
  seq: number;
  id: string;
  job_id: string;
  event_type: string;
  status: JobStatus;
  worker_id?: string | null;
  message: string;
  data: Record<string, unknown>;
  created_at: string;
}

export interface WorkerInfo {
  id: string;
  hostname: string;
  runtime: 'go' | 'rust';
  version: string;
  concurrency: number;
  supported_types: string[];
  status: 'online' | 'busy' | 'draining' | 'offline';
  online: boolean;
  current_jobs: number;
  jobs_completed: number;
  jobs_failed: number;
  memory_rss_bytes?: number;
  cpu_percent?: number;
  started_at: string;
  last_heartbeat_at: string;
  uptime_seconds: number;
}

export interface QueueStats {
  name: string;
  priority?: string;
  runtime?: string;
  messages_ready: number;
  messages_unacked: number;
  messages_total: number;
  consumers: number;
  broker_reachable: boolean;
}

export interface Statistics {
  total_jobs: number;
  pending_jobs: number;
  queued_jobs: number;
  running_jobs: number;
  retrying_jobs?: number;
  succeeded_jobs: number;
  failed_jobs: number;
  dead_lettered_jobs?: number;
  cancelled_jobs: number;
  pending_outbox: number;
  active_backlog?: number;
  online_workers: number;
  total_workers: number;
  avg_exec_ms: number;
  avg_queue_wait_ms: number;
}

export interface ParameterSpec {
  name: string;
  type: string;
  required: boolean;
  default?: unknown;
  description: string;
  options?: string[];
  min?: number;
  max?: number;
}

export interface JobTypeSpec {
  type: string;
  name: string;
  category: string;
  description: string;
  requires_input_file: boolean;
  accepted_content_types: string[];
  supported_runtimes?: Array<'go' | 'rust'>;
  parameters: ParameterSpec[];
}

export interface ListJobsResponse {
  items: Job[];
  total: number;
  limit: number;
  offset: number;
}

export interface BenchmarkMetrics {
  submit_ms: number;
  total_duration_ms: number;
  complete_jobs_per_s: number;
  jobs_succeeded: number;
  jobs_failed: number;
  exec_mean_ms: number;
  exec_p50_ms: number;
  exec_p95_ms: number;
  exec_p99_ms: number;
  queue_wait_p50_ms: number;
  queue_wait_p95_ms: number;
  e2e_p50_ms: number;
  e2e_p95_ms: number;
  e2e_p99_ms: number;
  output_bytes: number;
  sample_hash?: string;
}

export interface BenchmarkRun {
  id: string;
  operation: string;
  runtime: 'go' | 'rust';
  workers: number;
  concurrency: number;
  job_count: number;
  warmup_count: number;
  metrics: BenchmarkMetrics;
  created_at: string;
}
