import type { JobStatus } from '../lib/types';
import { statusColorVar } from '../lib/format';

interface StatusPillProps {
  status: JobStatus;
  pulse?: boolean;
}

export function StatusPill({ status, pulse }: StatusPillProps) {
  const colors = statusColorVar(status);
  const shouldPulse = pulse ?? (status === 'running' || status === 'queued' || status === 'pending');

  return (
    <span
      className="inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 font-mono text-[11px] uppercase tracking-[0.06em]"
      style={{
        backgroundColor: colors.bg,
        color: colors.text,
      }}
    >
      <span className="relative flex h-1.5 w-1.5">
        {shouldPulse && (
          <span
            className="absolute inline-flex h-full w-full animate-ping rounded-full opacity-60"
            style={{ backgroundColor: colors.dot }}
          />
        )}
        <span
          className="relative inline-flex h-1.5 w-1.5 rounded-full"
          style={{ backgroundColor: colors.dot }}
        />
      </span>
      {status}
    </span>
  );
}
