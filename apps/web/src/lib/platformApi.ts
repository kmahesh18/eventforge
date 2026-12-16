import { API_BASE_URL, ApiError } from './api';
import { getAuthHeaders, setMemoryCsrfToken } from './auth';

async function p4Request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers: Record<string, string> = {
    ...getAuthHeaders(),
    ...((init.headers as Record<string, string>) ?? {}),
  };
  const res = await fetch(`${API_BASE_URL}${path}`, {
    ...init,
    credentials: 'include',
    headers,
  });
  if (!res.ok) {
    let code = 'HTTP_ERROR';
    let message = `Request failed (${res.status})`;
    try {
      const body = await res.json();
      if (body?.error) {
        code = body.error.code || code;
        message = body.error.message || message;
      }
    } catch {
      // ignore non-JSON
    }
    throw new ApiError(res.status, code, message);
  }
  return res.json() as Promise<T>;
}

export async function registerUser(email: string, password: string, display_name: string) {
  const res = await p4Request<{ csrf_token: string }>('/api/v1/auth/register', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ email, password, display_name }),
  });
  if (res.csrf_token) setMemoryCsrfToken(res.csrf_token);
  return res;
}

export async function loginUser(email: string, password: string) {
  const res = await p4Request<{ csrf_token: string }>('/api/v1/auth/login', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ email, password }),
  });
  if (res.csrf_token) setMemoryCsrfToken(res.csrf_token);
  return res;
}

export async function listSessions() {
  return p4Request<{
    items: Array<{
      id: string;
      user_agent: string;
      ip_address: string;
      expires_at: string;
      last_seen_at: string;
      current: boolean;
    }>;
  }>('/api/v1/auth/sessions');
}

export async function revokeSession(id: string) {
  return p4Request('/api/v1/auth/sessions/' + id, { method: 'DELETE' });
}

export async function logoutAllSessions() {
  return p4Request('/api/v1/auth/logout-all', { method: 'POST' });
}

export async function changePassword(current_password: string, new_password: string) {
  return p4Request('/api/v1/auth/password', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ current_password, new_password }),
  });
}

export async function createOrganization(name: string) {
  return p4Request('/api/v1/organizations', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name }),
  });
}

export async function listOrgMembers(orgId: string) {
  return p4Request<{
    items: Array<{ user_id: string; email: string; display_name: string; role: string; joined_at: string }>;
  }>(`/api/v1/organizations/${orgId}/members`);
}

export async function addOrgMember(orgId: string, email: string, role: string) {
  return p4Request(`/api/v1/organizations/${orgId}/members`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ email, role }),
  });
}

export async function createProject(organization_id: string, name: string, description: string) {
  return p4Request('/api/v1/projects', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ organization_id, name, description }),
  });
}

export interface APIKeyItem {
  id: string;
  name: string;
  key_prefix: string;
  scopes: string[];
  expires_at?: string | null;
  revoked_at?: string | null;
  last_used_at?: string | null;
  created_at: string;
}

export async function listAPIKeys(projectId: string) {
  return p4Request<{ items: APIKeyItem[]; available_scopes: string[] }>(
    `/api/v1/projects/${projectId}/api-keys`,
  );
}

export async function createAPIKey(projectId: string, name: string, scopes: string[], expires_in_days?: number) {
  return p4Request<{ api_key: APIKeyItem; secret: string }>(`/api/v1/projects/${projectId}/api-keys`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name, scopes, expires_in_days }),
  });
}

export async function revokeAPIKey(projectId: string, keyId: string) {
  return p4Request(`/api/v1/projects/${projectId}/api-keys/${keyId}`, { method: 'DELETE' });
}

export async function listAuditLogs(projectId: string) {
  return p4Request<{
    items: Array<{
      id: number;
      action: string;
      resource_type: string;
      resource_id: string;
      ip_address: string;
      created_at: string;
    }>;
  }>(`/api/v1/projects/${projectId}/audit-logs`);
}

// --- Schedules ---
export interface ScheduleItem {
  id: string;
  name: string;
  description: string;
  schedule_kind: 'cron' | 'interval' | 'once';
  cron_expression?: string | null;
  interval_seconds?: number | null;
  timezone: string;
  target_kind: 'job' | 'workflow';
  job_type?: string | null;
  workflow_id?: string | null;
  missed_run_policy: string;
  overlap_policy: string;
  paused: boolean;
  next_run_at?: string | null;
  last_run_at?: string | null;
  created_at: string;
}

export async function listSchedules() {
  return p4Request<{ items: ScheduleItem[] }>('/api/v1/schedules');
}

export async function createSchedule(body: Record<string, unknown>) {
  return p4Request<ScheduleItem>('/api/v1/schedules', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
}

export async function previewSchedule(body: Record<string, unknown>) {
  return p4Request<{ next_runs: string[] }>('/api/v1/schedules/preview', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
}

export async function pauseSchedule(id: string) {
  return p4Request<ScheduleItem>(`/api/v1/schedules/${id}/pause`, { method: 'POST' });
}

export async function resumeSchedule(id: string) {
  return p4Request<ScheduleItem>(`/api/v1/schedules/${id}/resume`, { method: 'POST' });
}

export async function triggerSchedule(id: string) {
  return p4Request(`/api/v1/schedules/${id}/trigger`, { method: 'POST' });
}

export async function deleteSchedule(id: string) {
  return p4Request(`/api/v1/schedules/${id}`, { method: 'DELETE' });
}

// --- Workflows ---
export interface WorkflowNodeDef {
  key: string;
  type: string;
  label: string;
  config: Record<string, unknown>;
  position_x: number;
  position_y: number;
}

export interface WorkflowEdgeDef {
  source: string;
  source_port?: string;
  target: string;
  target_port?: string;
  condition_branch?: string;
}

export interface WorkflowItem {
  id: string;
  name: string;
  description: string;
  current_version: number;
  max_concurrency: number;
  definition: { nodes: WorkflowNodeDef[]; edges: WorkflowEdgeDef[] };
  created_at: string;
  updated_at: string;
}

export interface WorkflowRunItem {
  id: string;
  workflow_id: string;
  status: string;
  triggered_by: string;
  error_message?: string | null;
  created_at: string;
  nodes?: Array<{
    id: string;
    node_key: string;
    node_type: string;
    status: string;
    job_id?: string | null;
    output_artifact_id?: string | null;
    error_message?: string | null;
  }>;
}

export async function listWorkflows() {
  return p4Request<{ items: WorkflowItem[] }>('/api/v1/workflows');
}

export async function createWorkflow(body: {
  name: string;
  description: string;
  max_concurrency?: number;
  definition: { nodes: WorkflowNodeDef[]; edges: WorkflowEdgeDef[] };
}) {
  return p4Request<WorkflowItem>('/api/v1/workflows', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
}

export async function updateWorkflow(
  id: string,
  body: {
    name: string;
    description: string;
    max_concurrency?: number;
    definition: { nodes: WorkflowNodeDef[]; edges: WorkflowEdgeDef[] };
  },
) {
  return p4Request<WorkflowItem>(`/api/v1/workflows/${id}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
}

export async function validateWorkflow(definition: { nodes: WorkflowNodeDef[]; edges: WorkflowEdgeDef[] }) {
  return p4Request<{ valid: boolean; topological_order?: string[]; error?: string }>('/api/v1/workflows/validate', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(definition),
  });
}

export async function startWorkflowRun(id: string, input_artifact_id?: string) {
  return p4Request<WorkflowRunItem>(`/api/v1/workflows/${id}/runs`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input_artifact_id ? { input_artifact_id } : {}),
  });
}

export async function getWorkflowRun(runId: string) {
  return p4Request<WorkflowRunItem>(`/api/v1/workflow-runs/${runId}`);
}

export async function listWorkflowRuns(workflowId?: string) {
  const path = workflowId ? `/api/v1/workflows/${workflowId}/runs` : '/api/v1/workflow-runs';
  return p4Request<{ items: WorkflowRunItem[] }>(path);
}

export async function cancelWorkflowRun(runId: string) {
  return p4Request<WorkflowRunItem>(`/api/v1/workflow-runs/${runId}/cancel`, { method: 'POST' });
}

// --- Webhooks ---
export interface WebhookItem {
  id: string;
  name: string;
  url: string;
  events: string[];
  active: boolean;
  created_at: string;
}

export async function listWebhooks() {
  return p4Request<{ items: WebhookItem[]; supported_events: string[] }>('/api/v1/webhooks');
}

export async function createWebhook(name: string, url: string, events: string[]) {
  return p4Request<{ webhook: WebhookItem; signing_secret: string }>('/api/v1/webhooks', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name, url, events }),
  });
}

export async function deleteWebhook(id: string) {
  return p4Request(`/api/v1/webhooks/${id}`, { method: 'DELETE' });
}

export async function rotateWebhookSecret(id: string) {
  return p4Request<{ signing_secret: string }>(`/api/v1/webhooks/${id}/rotate-secret`, { method: 'POST' });
}

export async function listWebhookDeliveries(id: string) {
  return p4Request<{
    items: Array<{
      id: string;
      event_type: string;
      status: string;
      attempt_count: number;
      response_status?: number | null;
      error_message?: string | null;
      created_at: string;
    }>;
  }>(`/api/v1/webhooks/${id}/deliveries`);
}
