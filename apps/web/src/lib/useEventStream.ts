import { useEffect, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { API_BASE_URL } from './api';
import type { JobEvent } from './types';

const EVENT_TYPES = [
  'job.created',
  'job.queued',
  'job.claimed',
  'job.started',
  'job.progress',
  'job.retry_scheduled',
  'job.retry_ready',
  'job.succeeded',
  'job.failed',
  'job.dead_lettered',
  'job.cancelled',
  'job.retried',
  'job.reclaimed',
];

export interface EventStreamState {
  connected: boolean;
  lastSeq: number;
  recentEvents: JobEvent[];
}

export function useEventStream(jobId?: string): EventStreamState {
  const queryClient = useQueryClient();
  const [connected, setConnected] = useState(false);
  const [lastSeq, setLastSeq] = useState(0);
  const [recentEvents, setRecentEvents] = useState<JobEvent[]>([]);
  const seenSeqRef = useRef<Set<number>>(new Set());
  const lastSeqRef = useRef<number>(0);

  useEffect(() => {
    let closed = false;
    let source: EventSource | null = null;
    let reconnectTimer: number | null = null;

    const connect = () => {
      if (closed) return;
      const params = new URLSearchParams();
      if (jobId) params.set('job_id', jobId);
      if (lastSeqRef.current > 0) params.set('last_event_id', String(lastSeqRef.current));
      const qs = params.toString();
      const url = `${API_BASE_URL}/api/v1/events/stream${qs ? `?${qs}` : ''}`;

      source = new EventSource(url);

      source.onopen = () => {
        setConnected(true);
      };

      const onSync = () => {
        void queryClient.invalidateQueries({ queryKey: ['statistics'] });
        void queryClient.invalidateQueries({ queryKey: ['queues'] });
        void queryClient.invalidateQueries({ queryKey: ['workers'] });
        void queryClient.invalidateQueries({ queryKey: ['jobs'] });
        void queryClient.invalidateQueries({ queryKey: ['batches'] });
        if (jobId) {
          void queryClient.invalidateQueries({ queryKey: ['job', jobId] });
          void queryClient.invalidateQueries({ queryKey: ['job-events', jobId] });
        }
      };

      const onEvent = (e: MessageEvent) => {
        try {
          const ev = JSON.parse(e.data) as JobEvent;
          if (seenSeqRef.current.has(ev.seq)) return;
          seenSeqRef.current.add(ev.seq);
          if (seenSeqRef.current.size > 4096) {
            const oldest = seenSeqRef.current.values().next().value;
            if (oldest !== undefined) seenSeqRef.current.delete(oldest);
          }
          if (ev.seq > lastSeqRef.current) {
            lastSeqRef.current = ev.seq;
            setLastSeq(ev.seq);
          }
          setRecentEvents((prev) => [ev, ...prev].slice(0, 40));

          // Keep TanStack Query caches fresh in real time.
          void queryClient.invalidateQueries({ queryKey: ['statistics'] });
          void queryClient.invalidateQueries({ queryKey: ['queues'] });
          void queryClient.invalidateQueries({ queryKey: ['workers'] });
          void queryClient.invalidateQueries({ queryKey: ['jobs'] });
          void queryClient.invalidateQueries({ queryKey: ['batches'] });
          void queryClient.invalidateQueries({ queryKey: ['batch'] });
          void queryClient.invalidateQueries({ queryKey: ['dead-letters'] });
          void queryClient.invalidateQueries({ queryKey: ['job', ev.job_id] });
          void queryClient.invalidateQueries({ queryKey: ['job-events', ev.job_id] });
        } catch {
          // Ignore malformed event payloads
        }
      };

      source.addEventListener('stream.sync', onSync as EventListener);
      for (const evtType of EVENT_TYPES) {
        source.addEventListener(evtType, onEvent as EventListener);
      }

      source.onerror = () => {
        setConnected(false);
        source?.close();
        if (!closed) {
          reconnectTimer = window.setTimeout(connect, 2500);
        }
      };
    };

    connect();

    return () => {
      closed = true;
      source?.close();
      if (reconnectTimer != null) {
        window.clearTimeout(reconnectTimer);
      }
    };
  }, [jobId, queryClient]);

  return { connected, lastSeq, recentEvents };
}
