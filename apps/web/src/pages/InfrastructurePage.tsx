import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Activity, ExternalLink, RefreshCw, Trash2 } from 'lucide-react';
import { apiFetch } from '../lib/api';

interface InfraService {
  name: string;
  role: string;
  status: 'healthy' | 'degraded' | 'unavailable' | 'disabled' | 'not_configured';
  detail: string;
  url?: string;
  profile?: string;
}

interface CacheStats {
  enabled: boolean;
  healthy: boolean;
  hits: number;
  misses: number;
  hit_ratio: number;
  invalidations: number;
  errors: number;
  avg_latency_ms: number;
}

interface InfraStatusResponse {
  storage_provider: string;
  queue_provider: string;
  valkey_enabled: boolean;
  kafka_enabled: boolean;
  tracing_enabled: boolean;
  grafana_url: string;
  prometheus_url: string;
  cache_stats: CacheStats;
  services: InfraService[];
}

interface InfraAnalyticsResponse {
  kafka_outbox_pending: number;
  daily_usage: Array<{
    date: string;
    runtime: string;
    jobs_submitted: number;
    jobs_succeeded: number;
    jobs_failed: number;
    jobs_retried: number;
    total_exec_ms: number;
  }>;
  recent_events: Array<{
    event_id: string;
    job_id: string;
    job_type: string;
    event_type: string;
    runtime: string;
    duration_ms: number;
    queue_wait_ms: number;
    trace_id?: string;
    occurred_at: string;
  }>;
}

const STATUS_STYLE: Record<InfraService['status'], { label: string; dot: string; text: string }> = {
  healthy: { label: 'Healthy', dot: 'bg-[#455B42]', text: 'text-[#455B42]' },
  degraded: { label: 'Degraded', dot: 'bg-amber-500', text: 'text-amber-700 dark:text-amber-400' },
  unavailable: { label: 'Unavailable', dot: 'bg-[#EA572C]', text: 'text-[#EA572C]' },
  disabled: { label: 'Disabled', dot: 'bg-[#9A968A]', text: 'text-[var(--ef-ink-muted)]' },
  not_configured: { label: 'Not configured', dot: 'bg-[#B5B0A4]', text: 'text-[var(--ef-ink-muted)]' },
};

export function InfrastructurePage() {
  const qc = useQueryClient();

  const statusQuery = useQuery({
    queryKey: ['infrastructure-status'],
    queryFn: () => apiFetch<InfraStatusResponse>('/api/v1/infrastructure/status'),
    refetchInterval: 8000,
  });

  const analyticsQuery = useQuery({
    queryKey: ['infrastructure-analytics'],
    queryFn: () => apiFetch<InfraAnalyticsResponse>('/api/v1/infrastructure/analytics'),
    refetchInterval: 10000,
  });

  const invalidateCache = useMutation({
    mutationFn: () => apiFetch('/api/v1/infrastructure/cache/invalidate', { method: 'POST' }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['infrastructure-status'] });
    },
  });

  const data = statusQuery.data;
  const services = data?.services ?? [];
  const svcByName = new Map(services.map((s) => [s.name, s]));
  const grafanaHealthy = svcByName.get('Grafana')?.status === 'healthy';
  const promHealthy = svcByName.get('Prometheus')?.status === 'healthy';

  return (
    <div className="mx-auto max-w-6xl space-y-12 px-4 py-10 sm:px-6">
      {/* Editorial Header */}
      <header className="flex flex-col gap-4 border-b border-[var(--ef-border)] pb-8 sm:flex-row sm:items-end sm:justify-between">
        <div>
          <p className="font-mono text-xs uppercase tracking-[0.2em] text-[var(--ef-ink-muted)]">
            System Topology &amp; Cloud-Native Profiles
          </p>
          <h1 className="mt-2 font-serif text-4xl tracking-tight text-[var(--ef-ink)] sm:text-5xl">
            Live <em className="italic text-[#EA572C]">infrastructure</em>
          </h1>
          <p className="mt-2 max-w-2xl text-sm text-[var(--ef-ink-muted)]">
            Real-time health of core services and optional Phase 5 profiles. Disabled optional profiles
            are shown honestly and never treated as errors.
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-3">
          {grafanaHealthy && data?.grafana_url && (
            <a
              href={data.grafana_url}
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center gap-1.5 border border-[var(--ef-border)] px-3.5 py-2 text-xs font-medium text-[var(--ef-ink)] transition hover:border-[#EA572C] hover:text-[#EA572C]"
            >
              Open Grafana <ExternalLink className="h-3.5 w-3.5" />
            </a>
          )}
          {promHealthy && data?.prometheus_url && (
            <a
              href={data.prometheus_url}
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center gap-1.5 border border-[var(--ef-border)] px-3.5 py-2 text-xs font-medium text-[var(--ef-ink)] transition hover:border-[#EA572C] hover:text-[#EA572C]"
            >
              Prometheus <ExternalLink className="h-3.5 w-3.5" />
            </a>
          )}
          <button
            type="button"
            onClick={() => void statusQuery.refetch()}
            className="inline-flex items-center gap-1.5 bg-[var(--ef-ink)] px-3.5 py-2 text-xs font-medium text-[var(--ef-bg)] transition hover:bg-[#EA572C]"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${statusQuery.isFetching ? 'animate-spin' : ''}`} />
            Refresh
          </button>
        </div>
      </header>

      {/* Inline Active Providers Summary (Editorial Typography, Not KPI Cards) */}
      <section className="flex flex-wrap items-baseline gap-x-12 gap-y-4 border-b border-[var(--ef-border)] pb-8">
        <div>
          <span className="block font-mono text-[11px] uppercase tracking-wider text-[var(--ef-ink-muted)]">
            Storage Provider
          </span>
          <span className="font-serif text-3xl text-[var(--ef-ink)]">
            {data?.storage_provider ?? 'local'}
          </span>
        </div>
        <div>
          <span className="block font-mono text-[11px] uppercase tracking-wider text-[var(--ef-ink-muted)]">
            Queue Transport
          </span>
          <span className="font-serif text-3xl text-[var(--ef-ink)]">
            {data?.queue_provider ?? 'rabbitmq'}
          </span>
        </div>
        <div>
          <span className="block font-mono text-[11px] uppercase tracking-wider text-[var(--ef-ink-muted)]">
            Cache Hit Ratio
          </span>
          <span className="font-serif text-3xl text-[var(--ef-ink)]">
            {data?.cache_stats?.enabled
              ? `${Math.round((data.cache_stats.hit_ratio ?? 0) * 100)}%`
              : 'Off'}
          </span>
        </div>
        <div>
          <span className="block font-mono text-[11px] uppercase tracking-wider text-[var(--ef-ink-muted)]">
            Kafka Outbox Pending
          </span>
          <span className="font-serif text-3xl text-[var(--ef-ink)]">
            {analyticsQuery.data?.kafka_outbox_pending ?? 0}
          </span>
        </div>
      </section>

      {/* Interactive Configured Architecture Map */}
      <section className="space-y-4">
        <div className="flex items-center justify-between">
          <h2 className="font-serif text-2xl text-[var(--ef-ink)]">Configured Architecture Map</h2>
          <span className="font-mono text-xs text-[var(--ef-ink-muted)]">
            Active data &amp; telemetry paths
          </span>
        </div>
        <div className="overflow-x-auto border border-[var(--ef-border)] bg-[var(--ef-surface)] p-6">
          <svg
            viewBox="0 0 920 260"
            className="h-auto w-full min-w-[640px]"
            role="img"
            aria-label="EventForge live architecture map"
          >
            {/* Connectors */}
            <g stroke="currentColor" strokeOpacity="0.3" strokeWidth="1.5" fill="none">
              <path d="M 150 90 L 245 90" />
              <path d="M 395 90 L 490 55" />
              <path d="M 395 90 L 490 130" />
              <path d="M 640 55 L 735 55" />
              <path d="M 640 130 L 735 130" />
              <path d="M 320 125 L 320 185" strokeDasharray="4 4" />
              <path d="M 565 165 L 565 185" strokeDasharray="4 4" />
            </g>

            {/* Nodes */}
            {[
              { x: 20, y: 55, title: 'Go API', sub: 'REST + SSE + /metrics', status: 'healthy' as const },
              {
                x: 245,
                y: 55,
                title: 'PostgreSQL 17',
                sub: 'Authoritative + Outbox',
                status: svcByName.get('PostgreSQL')?.status ?? 'unavailable',
              },
              {
                x: 490,
                y: 20,
                title: data?.queue_provider === 'sqs' ? 'SQS Emulator' : 'RabbitMQ 4',
                sub: 'Work Distribution',
                status:
                  data?.queue_provider === 'sqs'
                    ? svcByName.get('Local AWS Emulator')?.status ?? 'disabled'
                    : svcByName.get('RabbitMQ')?.status ?? 'unavailable',
              },
              {
                x: 735,
                y: 20,
                title: 'Go + Rust Workers',
                sub: `${svcByName.get('Go Workers')?.detail ?? '0'} · ${svcByName.get('Rust Workers')?.detail ?? '0'}`,
                status:
                  svcByName.get('Go Workers')?.status === 'healthy' ||
                  svcByName.get('Rust Workers')?.status === 'healthy'
                    ? ('healthy' as const)
                    : ('unavailable' as const),
              },
              {
                x: 490,
                y: 100,
                title: 'Apache Kafka',
                sub: 'Replayable Analytics',
                status: svcByName.get('Apache Kafka')?.status ?? 'disabled',
              },
              {
                x: 735,
                y: 100,
                title: data?.storage_provider === 's3' ? 'S3 Object Store' : 'Local Artifacts',
                sub: data?.storage_provider === 's3' ? 'Local AWS Emulator' : '.data/artifacts',
                status:
                  data?.storage_provider === 's3'
                    ? svcByName.get('Local AWS Emulator')?.status ?? 'disabled'
                    : ('healthy' as const),
              },
              {
                x: 245,
                y: 185,
                title: 'Valkey Cache',
                sub: 'Cache & Rate Limit',
                status: svcByName.get('Valkey')?.status ?? 'disabled',
              },
              {
                x: 490,
                y: 185,
                title: 'OTEL + Grafana',
                sub: 'Metrics · Logs · Traces',
                status:
                  grafanaHealthy || svcByName.get('Tempo & OTEL')?.status === 'healthy'
                    ? ('healthy' as const)
                    : ('not_configured' as const),
              },
            ].map((node) => {
              const stroke =
                node.status === 'healthy'
                  ? '#455B42'
                  : node.status === 'unavailable'
                    ? '#EA572C'
                    : '#9A968A';
              return (
                <g key={node.title} transform={`translate(${node.x}, ${node.y})`}>
                  <rect
                    width="156"
                    height="62"
                    rx="4"
                    fill="var(--ef-bg)"
                    stroke={stroke}
                    strokeWidth="1.5"
                  />
                  <circle cx="14" cy="18" r="4" fill={stroke} />
                  <text
                    x="25"
                    y="22"
                    fontSize="12"
                    fontWeight="600"
                    fill="currentColor"
                    className="font-sans"
                  >
                    {node.title}
                  </text>
                  <text
                    x="14"
                    y="44"
                    fontSize="9.5"
                    fill="currentColor"
                    opacity="0.65"
                    className="font-mono"
                  >
                    {node.sub}
                  </text>
                </g>
              );
            })}
          </svg>
        </div>
      </section>

      {/* Editorial Service Status Table */}
      <section className="space-y-4">
        <div className="flex items-center justify-between">
          <h2 className="font-serif text-2xl text-[var(--ef-ink)]">Service Health Matrix</h2>
          {data?.cache_stats?.enabled && (
            <button
              type="button"
              onClick={() => invalidateCache.mutate()}
              className="inline-flex items-center gap-1.5 border border-[var(--ef-border)] px-3 py-1.5 text-xs text-[var(--ef-ink)] transition hover:border-[#EA572C] hover:text-[#EA572C]"
            >
              <Trash2 className="h-3.5 w-3.5" />
              Invalidate Project Cache
            </button>
          )}
        </div>
        <div className="divide-y divide-[var(--ef-border)] border-y border-[var(--ef-border)]">
          {services.map((svc) => {
            const st = STATUS_STYLE[svc.status] ?? STATUS_STYLE.disabled;
            return (
              <div
                key={svc.name}
                className="flex flex-col gap-2 py-3.5 sm:flex-row sm:items-center sm:justify-between"
              >
                <div className="min-w-0">
                  <div className="flex items-center gap-3">
                    <span className="font-medium text-[var(--ef-ink)]">{svc.name}</span>
                    {svc.profile && (
                      <span className="font-mono text-[10px] uppercase tracking-wider text-[var(--ef-ink-muted)]">
                        [{svc.profile}]
                      </span>
                    )}
                  </div>
                  <p className="text-xs text-[var(--ef-ink-muted)]">
                    {svc.role} — {svc.detail}
                  </p>
                </div>
                <div className="flex items-center gap-4">
                  <span className={`inline-flex items-center gap-2 font-mono text-xs ${st.text}`}>
                    <span className={`h-2 w-2 rounded-full ${st.dot}`} />
                    {st.label}
                  </span>
                </div>
              </div>
            );
          })}
        </div>
      </section>

      {/* Kafka Analytics Stream Preview */}
      <section className="space-y-4">
        <div className="flex items-center gap-2">
          <Activity className="h-4 w-4 text-[#EA572C]" />
          <h2 className="font-serif text-2xl text-[var(--ef-ink)]">
            Kafka Analytics &amp; Daily Usage
          </h2>
        </div>
        {(analyticsQuery.data?.recent_events?.length ?? 0) === 0 ? (
          <p className="border border-dashed border-[var(--ef-border)] p-6 text-sm text-[var(--ef-ink-muted)]">
            No Kafka consumer analytics recorded yet. Start the streaming profile (
            <code className="font-mono text-xs">make kafka-up</code>) and run jobs to populate
            replayable execution analytics.
          </p>
        ) : (
          <div className="overflow-x-auto border border-[var(--ef-border)]">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-[var(--ef-border)] bg-[var(--ef-surface)] font-mono uppercase text-[var(--ef-ink-muted)]">
                <tr>
                  <th className="px-3 py-2">Event</th>
                  <th className="px-3 py-2">Job Type</th>
                  <th className="px-3 py-2">Runtime</th>
                  <th className="px-3 py-2">Duration</th>
                  <th className="px-3 py-2">Trace ID</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[var(--ef-border)] font-mono">
                {analyticsQuery.data?.recent_events.slice(0, 10).map((ev) => (
                  <tr key={ev.event_id}>
                    <td className="px-3 py-2 text-[var(--ef-ink)]">{ev.event_type}</td>
                    <td className="px-3 py-2">{ev.job_type}</td>
                    <td className="px-3 py-2">{ev.runtime}</td>
                    <td className="px-3 py-2">{ev.duration_ms}ms</td>
                    <td className="px-3 py-2 text-[var(--ef-ink-muted)]">
                      {ev.trace_id ? ev.trace_id.slice(0, 16) + '…' : '—'}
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
