import { motion } from 'motion/react';
import type { QueueStats, Statistics } from '../lib/types';

/**
 * Editorial conceptual flow illustration for the Landing Page.
 * Explicitly labeled as a conceptual diagram (not live metrics).
 */
export function ConceptualFlowGraphic() {
  return (
    <div className="relative w-full">
      <div className="mb-3 flex items-center justify-between text-[11px] font-mono uppercase tracking-[0.12em] text-[var(--ef-muted)]">
        <span>Conceptual Execution Flow</span>
        <span>Outbox → RabbitMQ → Workers → Durable State</span>
      </div>
      <div className="relative overflow-hidden rounded-2xl border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] p-4 sm:p-6">
        <svg
          viewBox="0 0 840 310"
          className="h-auto w-full"
          role="img"
          aria-label="Conceptual diagram showing jobs entering a durable queue, routing to workers, succeeding along the primary path, or branching to an alternate recovery path on failure"
        >
          <defs>
            <linearGradient id="ef-warm-path" x1="0%" y1="0%" x2="100%" y2="0%">
              <stop offset="0%" stopColor="var(--ef-accent)" stopOpacity="0.9" />
              <stop offset="100%" stopColor="var(--ef-sage)" stopOpacity="0.9" />
            </linearGradient>
          </defs>

          {/* Subtle editorial guide lines */}
          <line x1="40" y1="155" x2="800" y2="155" stroke="var(--ef-border)" strokeDasharray="3 6" />

          {/* Primary organic paths */}
          <path
            id="path-submit-queue"
            d="M 110 155 C 180 155, 200 155, 270 155"
            fill="none"
            stroke="var(--ef-border-strong)"
            strokeWidth="2.5"
          />
          <path
            id="path-queue-worker-a"
            d="M 355 155 C 415 155, 430 92, 495 92"
            fill="none"
            stroke="var(--ef-border-strong)"
            strokeWidth="2.5"
          />
          <path
            id="path-queue-worker-b"
            d="M 355 155 C 415 155, 430 218, 495 218"
            fill="none"
            stroke="var(--ef-border-strong)"
            strokeWidth="2.5"
          />
          <path
            id="path-worker-a-success"
            d="M 580 92 C 645 92, 665 118, 725 118"
            fill="none"
            stroke="var(--ef-sage)"
            strokeWidth="2.5"
            strokeOpacity="0.65"
          />
          <path
            id="path-worker-b-success"
            d="M 580 218 C 635 218, 660 128, 725 124"
            fill="none"
            stroke="var(--ef-sage)"
            strokeWidth="2"
            strokeOpacity="0.45"
          />
          {/* Alternate failure / retry branch */}
          <path
            id="path-worker-b-fail"
            d="M 580 218 C 645 218, 665 256, 725 256"
            fill="none"
            stroke="var(--ef-danger)"
            strokeWidth="2"
            strokeDasharray="5 5"
            strokeOpacity="0.7"
          />

          {/* Animated job tokens travelling smoothly along paths */}
          <motion.circle
            r="5.5"
            fill="var(--ef-accent)"
            initial={{ cx: 110, cy: 155, opacity: 0 }}
            animate={{
              cx: [110, 270, 355, 495, 580, 725],
              cy: [155, 155, 155, 92, 92, 118],
              opacity: [0, 1, 1, 1, 1, 0],
            }}
            transition={{ duration: 4.8, repeat: Infinity, ease: 'easeInOut' }}
          />
          <motion.circle
            r="5"
            fill="var(--ef-sage)"
            initial={{ cx: 110, cy: 155, opacity: 0 }}
            animate={{
              cx: [110, 270, 355, 495, 580, 725],
              cy: [155, 155, 155, 218, 218, 124],
              opacity: [0, 1, 1, 1, 1, 0],
            }}
            transition={{ duration: 5.4, delay: 1.6, repeat: Infinity, ease: 'easeInOut' }}
          />
          <motion.circle
            r="4.5"
            fill="var(--ef-danger)"
            initial={{ cx: 495, cy: 218, opacity: 0 }}
            animate={{
              cx: [495, 580, 725],
              cy: [218, 218, 256],
              opacity: [0, 1, 0],
            }}
            transition={{ duration: 3.8, delay: 2.8, repeat: Infinity, ease: 'easeInOut' }}
          />

          {/* Node 1: API + Outbox */}
          <g transform="translate(26, 118)">
            <rect
              width="92"
              height="74"
              rx="14"
              fill="var(--ef-bg)"
              stroke="var(--ef-border-strong)"
              strokeWidth="1.5"
            />
            <text x="46" y="33" textAnchor="middle" fill="var(--ef-ink)" fontSize="13" fontWeight="500">
              API + Outbox
            </text>
            <text x="46" y="52" textAnchor="middle" fill="var(--ef-muted)" fontSize="10" fontFamily="var(--font-mono)">
              202 Accepted
            </text>
          </g>

          {/* Node 2: Durable Queue */}
          <g transform="translate(268, 114)">
            <rect
              width="92"
              height="82"
              rx="16"
              fill="var(--ef-surface)"
              stroke="var(--ef-accent)"
              strokeWidth="1.75"
            />
            <text x="46" y="36" textAnchor="middle" fill="var(--ef-ink)" fontSize="13" fontWeight="500">
              RabbitMQ
            </text>
            <text x="46" y="55" textAnchor="middle" fill="var(--ef-muted)" fontSize="10" fontFamily="var(--font-mono)">
              durable queue
            </text>
          </g>

          {/* Node 3A: Worker A */}
          <g transform="translate(492, 56)">
            <rect
              width="92"
              height="72"
              rx="14"
              fill="var(--ef-bg)"
              stroke="var(--ef-border-strong)"
              strokeWidth="1.5"
            />
            <text x="46" y="33" textAnchor="middle" fill="var(--ef-ink)" fontSize="13" fontWeight="500">
              Worker 01
            </text>
            <text x="46" y="51" textAnchor="middle" fill="var(--ef-muted)" fontSize="10" fontFamily="var(--font-mono)">
              lease fenced
            </text>
          </g>

          {/* Node 3B: Worker B */}
          <g transform="translate(492, 182)">
            <rect
              width="92"
              height="72"
              rx="14"
              fill="var(--ef-bg)"
              stroke="var(--ef-border-strong)"
              strokeWidth="1.5"
            />
            <text x="46" y="33" textAnchor="middle" fill="var(--ef-ink)" fontSize="13" fontWeight="500">
              Worker 02
            </text>
            <text x="46" y="51" textAnchor="middle" fill="var(--ef-muted)" fontSize="10" fontFamily="var(--font-mono)">
              manual ack
            </text>
          </g>

          {/* Node 4A: Succeeded Destination */}
          <g transform="translate(722, 84)">
            <rect
              width="94"
              height="68"
              rx="14"
              fill="var(--ef-sage-soft)"
              stroke="var(--ef-sage)"
              strokeWidth="1.5"
            />
            <text x="47" y="31" textAnchor="middle" fill="var(--ef-sage)" fontSize="13" fontWeight="600">
              Succeeded
            </text>
            <text x="47" y="49" textAnchor="middle" fill="var(--ef-muted)" fontSize="10" fontFamily="var(--font-mono)">
              artifact + SSE
            </text>
          </g>

          {/* Node 4B: Failed / Retry Path */}
          <g transform="translate(722, 224)">
            <rect
              width="94"
              height="64"
              rx="14"
              fill="var(--ef-danger-soft)"
              stroke="var(--ef-danger)"
              strokeWidth="1.25"
              strokeDasharray="4 3"
            />
            <text x="47" y="29" textAnchor="middle" fill="var(--ef-danger)" fontSize="12.5" fontWeight="500">
              Failed / Retry
            </text>
            <text x="47" y="46" textAnchor="middle" fill="var(--ef-muted)" fontSize="10" fontFamily="var(--font-mono)">
              safe replay
            </text>
          </g>
        </svg>
      </div>
    </div>
  );
}

/**
 * Live Workspace Pipeline Visualization driven strictly by real backend metrics.
 */
export function LivePipelineDiagram({
  stats,
  queue,
}: {
  stats?: Statistics;
  queue?: QueueStats;
}) {
  const pending = (stats?.pending_jobs ?? 0) + (stats?.pending_outbox ?? 0);
  const queued = Math.max(stats?.queued_jobs ?? 0, queue?.messages_ready ?? 0);
  const running = stats?.running_jobs ?? 0;
  const succeeded = stats?.succeeded_jobs ?? 0;
  const failed = stats?.failed_jobs ?? 0;
  const onlineWorkers = stats?.online_workers ?? 0;

  const stages = [
    {
      label: 'Outbox & Pending',
      value: pending,
      detail: `${stats?.pending_outbox ?? 0} outbox rows`,
      active: pending > 0,
      accent: 'var(--ef-amber)',
    },
    {
      label: 'RabbitMQ Queue',
      value: queued,
      detail: queue?.broker_reachable ? `${queue.consumers} consumer(s)` : 'broker checking',
      active: queued > 0,
      accent: 'var(--ef-accent)',
    },
    {
      label: 'Active Workers',
      value: running,
      detail: `${onlineWorkers} online worker${onlineWorkers === 1 ? '' : 's'}`,
      active: running > 0,
      accent: 'var(--ef-accent)',
    },
    {
      label: 'Completed',
      value: succeeded,
      detail: failed > 0 ? `${failed} failed` : '0 failed',
      active: succeeded > 0,
      accent: 'var(--ef-sage)',
    },
  ];

  return (
    <div className="rounded-2xl border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] p-5 sm:p-7">
      <div className="mb-5 flex flex-wrap items-center justify-between gap-2">
        <div>
          <span className="font-mono text-[11px] uppercase tracking-[0.12em] text-[var(--ef-muted)]">
            Live Queue Topology
          </span>
          <h2 className="mt-0.5 font-editorial text-2xl text-[var(--ef-ink)]">
            Real-time pipeline state
          </h2>
        </div>
        <span className="font-mono text-xs text-[var(--ef-muted)]">
          {queue?.name ?? 'eventforge.jobs'} · {queue?.broker_reachable ? 'broker connected' : 'reconnecting'}
        </span>
      </div>

      <div className="grid grid-cols-1 gap-4 sm:grid-cols-4">
        {stages.map((stage, i) => (
          <div key={stage.label} className="relative flex flex-col">
            <div className="flex items-center gap-2">
              <span
                className="h-2 w-2 rounded-full"
                style={{
                  backgroundColor: stage.active ? stage.accent : 'var(--ef-border-strong)',
                }}
              />
              <span className="font-mono text-[11px] uppercase tracking-[0.08em] text-[var(--ef-muted)]">
                0{i + 1} · {stage.label}
              </span>
            </div>
            <div className="mt-2 flex items-baseline gap-2">
              <span className="font-editorial text-4xl leading-none text-[var(--ef-ink)]">
                {stage.value}
              </span>
              {stage.active && i < 3 && (
                <motion.span
                  animate={{ opacity: [0.3, 1, 0.3] }}
                  transition={{ duration: 1.6, repeat: Infinity }}
                  className="font-mono text-[11px] text-[var(--ef-accent)]"
                >
                  flowing
                </motion.span>
              )}
            </div>
            <p className="mt-1.5 font-mono text-xs text-[var(--ef-muted)]">{stage.detail}</p>
            {i < stages.length - 1 && (
              <div
                aria-hidden="true"
                className="mt-4 hidden h-[1px] w-full bg-[var(--ef-border)] sm:block"
              />
            )}
          </div>
        ))}
      </div>
    </div>
  );
}
