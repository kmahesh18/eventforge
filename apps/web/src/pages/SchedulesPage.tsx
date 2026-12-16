import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from 'react-router-dom';
import { CalendarClock, Pause, Play, Plus, Trash2, Zap } from 'lucide-react';
import { useAuth } from '../lib/auth';
import {
  createSchedule,
  deleteSchedule,
  listSchedules,
  listWorkflows,
  pauseSchedule,
  previewSchedule,
  resumeSchedule,
  triggerSchedule,
} from '../lib/platformApi';

const PRESETS = [
  { label: 'Every 5 min', cron: '*/5 * * * *' },
  { label: 'Hourly', cron: '0 * * * *' },
  { label: 'Daily 09:00', cron: '0 9 * * *' },
  { label: 'Weekdays 08:30', cron: '30 8 * * 1-5' },
];

export function SchedulesPage() {
  const { authenticated } = useAuth();
  const queryClient = useQueryClient();

  const [name, setName] = useState('Daily Asset Checksum');
  const [kind, setKind] = useState<'cron' | 'interval'>('cron');
  const [cronExpr, setCronExpr] = useState('0 9 * * *');
  const [intervalSec, setIntervalSec] = useState(300);
  const [timezone, setTimezone] = useState('Asia/Kolkata');
  const [targetKind, setTargetKind] = useState<'job' | 'workflow'>('job');
  const [jobType, setJobType] = useState('file.checksum');
  const [workflowId, setWorkflowId] = useState('');
  const [missedPolicy, setMissedPolicy] = useState<'skip' | 'execute_once' | 'catch_up'>('skip');
  const [overlapPolicy, setOverlapPolicy] = useState<'allow' | 'skip'>('skip');
  const [previewRuns, setPreviewRuns] = useState<string[]>([]);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);

  const schedulesQuery = useQuery({
    queryKey: ['schedules'],
    queryFn: listSchedules,
    enabled: authenticated,
    refetchInterval: 5000,
  });

  const workflowsQuery = useQuery({
    queryKey: ['workflows'],
    queryFn: listWorkflows,
    enabled: authenticated,
  });

  const handlePreview = async () => {
    setErrorMsg(null);
    try {
      const res = await previewSchedule({
        schedule_kind: kind,
        cron_expression: cronExpr,
        interval_seconds: intervalSec,
        timezone,
        count: 5,
      });
      setPreviewRuns(res.next_runs);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Preview failed');
    }
  };

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrorMsg(null);
    try {
      await createSchedule({
        name,
        schedule_kind: kind,
        cron_expression: kind === 'cron' ? cronExpr : '',
        interval_seconds: kind === 'interval' ? intervalSec : 0,
        timezone,
        target_kind: targetKind,
        job_type: targetKind === 'job' ? jobType : '',
        workflow_id: targetKind === 'workflow' && workflowId ? workflowId : undefined,
        missed_run_policy: missedPolicy,
        overlap_policy: overlapPolicy,
        payload: {},
      });
      void queryClient.invalidateQueries({ queryKey: ['schedules'] });
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Create schedule failed');
    }
  };

  if (!authenticated) {
    return (
      <div className="py-16 text-center space-y-4">
        <h1 className="text-display-lg text-[var(--ef-ink)]">
          Durable <span className="italic">schedules.</span>
        </h1>
        <p className="text-sm text-[var(--ef-muted)]">
          Sign in to configure timezone-aware cron and interval schedules backed by PostgreSQL.
        </p>
        <Link
          to="/register"
          className="inline-flex rounded-full bg-[var(--ef-ink)] px-5 py-2.5 text-sm font-medium text-[var(--ef-bg)]"
        >
          Create Workspace
        </Link>
      </div>
    );
  }

  const schedules = schedulesQuery.data?.items ?? [];

  return (
    <div className="space-y-12">
      <header className="border-b border-[var(--ef-border)] pb-8">
        <span className="font-mono text-xs uppercase tracking-[0.14em] text-[var(--ef-muted)]">
          PostgreSQL-Backed Scheduler · Deduplicated
        </span>
        <h1 className="text-display-lg mt-1 text-[var(--ef-ink)]">
          Durable <span className="italic">schedules.</span>
        </h1>
        <p className="mt-2 max-w-2xl text-sm text-[var(--ef-ink-secondary)]">
          Schedule recurring jobs or DAG workflows with IANA timezones (including{' '}
          <code className="font-mono text-xs">Asia/Kolkata</code>), missed-run policies, and
          duplicate-proof PostgreSQL claiming.
        </p>
      </header>

      <form
        onSubmit={(e) => void handleCreate(e)}
        className="grid grid-cols-1 gap-8 rounded-2xl border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] p-6 lg:grid-cols-12"
      >
        <div className="space-y-4 lg:col-span-7">
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <label className="block space-y-1">
              <span className="font-mono text-[11px] uppercase text-[var(--ef-muted)]">Schedule Name</span>
              <input
                type="text"
                required
                value={name}
                onChange={(e) => setName(e.target.value)}
                className="w-full rounded-lg border border-[var(--ef-border)] bg-[var(--ef-bg)] px-3 py-2 text-sm text-[var(--ef-ink)]"
              />
            </label>
            <label className="block space-y-1">
              <span className="font-mono text-[11px] uppercase text-[var(--ef-muted)]">Timezone</span>
              <select
                value={timezone}
                onChange={(e) => setTimezone(e.target.value)}
                className="w-full rounded-lg border border-[var(--ef-border)] bg-[var(--ef-bg)] px-3 py-2 font-mono text-xs text-[var(--ef-ink)]"
              >
                <option value="Asia/Kolkata">Asia/Kolkata (IST)</option>
                <option value="UTC">UTC</option>
                <option value="America/New_York">America/New_York</option>
                <option value="Europe/London">Europe/London</option>
              </select>
            </label>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            {(['cron', 'interval'] as const).map((k) => (
              <button
                key={k}
                type="button"
                onClick={() => setKind(k)}
                className={`rounded-full px-3.5 py-1 font-mono text-xs uppercase ${
                  kind === k
                    ? 'bg-[var(--ef-ink)] text-[var(--ef-bg)]'
                    : 'border border-[var(--ef-border)] text-[var(--ef-muted)]'
                }`}
              >
                {k}
              </button>
            ))}
            {kind === 'cron' &&
              PRESETS.map((p) => (
                <button
                  key={p.label}
                  type="button"
                  onClick={() => setCronExpr(p.cron)}
                  className="rounded-full border border-[var(--ef-border)] px-2.5 py-1 font-mono text-[11px] text-[var(--ef-muted)] hover:text-[var(--ef-ink)]"
                >
                  {p.label}
                </button>
              ))}
          </div>

          <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
            {kind === 'cron' ? (
              <label className="block space-y-1">
                <span className="font-mono text-[11px] uppercase text-[var(--ef-muted)]">Cron (5-field)</span>
                <input
                  type="text"
                  value={cronExpr}
                  onChange={(e) => setCronExpr(e.target.value)}
                  className="w-full rounded-lg border border-[var(--ef-border)] bg-[var(--ef-bg)] px-3 py-2 font-mono text-xs text-[var(--ef-ink)]"
                />
              </label>
            ) : (
              <label className="block space-y-1">
                <span className="font-mono text-[11px] uppercase text-[var(--ef-muted)]">Interval (sec)</span>
                <input
                  type="number"
                  min={10}
                  value={intervalSec}
                  onChange={(e) => setIntervalSec(Number(e.target.value))}
                  className="w-full rounded-lg border border-[var(--ef-border)] bg-[var(--ef-bg)] px-3 py-2 font-mono text-xs text-[var(--ef-ink)]"
                />
              </label>
            )}

            <label className="block space-y-1">
              <span className="font-mono text-[11px] uppercase text-[var(--ef-muted)]">Target</span>
              <select
                value={targetKind}
                onChange={(e) => setTargetKind(e.target.value as 'job' | 'workflow')}
                className="w-full rounded-lg border border-[var(--ef-border)] bg-[var(--ef-bg)] px-3 py-2 font-mono text-xs text-[var(--ef-ink)]"
              >
                <option value="job">Job Operation</option>
                <option value="workflow">DAG Workflow</option>
              </select>
            </label>

            {targetKind === 'job' ? (
              <label className="block space-y-1">
                <span className="font-mono text-[11px] uppercase text-[var(--ef-muted)]">Job Type</span>
                <select
                  value={jobType}
                  onChange={(e) => setJobType(e.target.value)}
                  className="w-full rounded-lg border border-[var(--ef-border)] bg-[var(--ef-bg)] px-3 py-2 font-mono text-xs text-[var(--ef-ink)]"
                >
                  <option value="file.checksum">file.checksum</option>
                  <option value="file.blake3">file.blake3</option>
                  <option value="image.resize">image.resize</option>
                  <option value="image.compress">image.compress</option>
                </select>
              </label>
            ) : (
              <label className="block space-y-1">
                <span className="font-mono text-[11px] uppercase text-[var(--ef-muted)]">Workflow</span>
                <select
                  value={workflowId}
                  onChange={(e) => setWorkflowId(e.target.value)}
                  className="w-full rounded-lg border border-[var(--ef-border)] bg-[var(--ef-bg)] px-3 py-2 font-mono text-xs text-[var(--ef-ink)]"
                >
                  <option value="">Select workflow...</option>
                  {(workflowsQuery.data?.items ?? []).map((w) => (
                    <option key={w.id} value={w.id}>
                      {w.name}
                    </option>
                  ))}
                </select>
              </label>
            )}
          </div>

          <div className="grid grid-cols-2 gap-4">
            <label className="block space-y-1">
              <span className="font-mono text-[11px] uppercase text-[var(--ef-muted)]">Missed-Run Policy</span>
              <select
                value={missedPolicy}
                onChange={(e) => setMissedPolicy(e.target.value as 'skip' | 'execute_once' | 'catch_up')}
                className="w-full rounded-lg border border-[var(--ef-border)] bg-[var(--ef-bg)] px-3 py-2 font-mono text-xs text-[var(--ef-ink)]"
              >
                <option value="skip">Skip missed runs</option>
                <option value="execute_once">Execute once after recovery</option>
                <option value="catch_up">Bounded catch-up (max 5)</option>
              </select>
            </label>
            <label className="block space-y-1">
              <span className="font-mono text-[11px] uppercase text-[var(--ef-muted)]">Overlap Policy</span>
              <select
                value={overlapPolicy}
                onChange={(e) => setOverlapPolicy(e.target.value as 'allow' | 'skip')}
                className="w-full rounded-lg border border-[var(--ef-border)] bg-[var(--ef-bg)] px-3 py-2 font-mono text-xs text-[var(--ef-ink)]"
              >
                <option value="skip">Skip if previous active</option>
                <option value="allow">Allow concurrent runs</option>
              </select>
            </label>
          </div>
        </div>

        <div className="flex flex-col justify-between gap-4 border-t border-[var(--ef-border)] pt-4 lg:col-span-5 lg:border-l lg:border-t-0 lg:pl-6 lg:pt-0">
          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <span className="font-mono text-[11px] uppercase text-[var(--ef-muted)]">
                Upcoming Executions
              </span>
              <button
                type="button"
                onClick={() => void handlePreview()}
                className="font-mono text-xs text-[var(--ef-accent)] underline underline-offset-4"
              >
                Preview next 5
              </button>
            </div>
            {previewRuns.length > 0 ? (
              <ul className="space-y-1 font-mono text-xs text-[var(--ef-ink)]">
                {previewRuns.map((t) => (
                  <li key={t}>{new Date(t).toLocaleString()}</li>
                ))}
              </ul>
            ) : (
              <p className="text-xs text-[var(--ef-muted)]">
                Click Preview to calculate exact upcoming runs in {timezone}.
              </p>
            )}
          </div>

          <div className="space-y-2">
            {errorMsg && <p className="font-mono text-xs text-red-600">{errorMsg}</p>}
            <button
              type="submit"
              className="inline-flex w-full items-center justify-center gap-2 rounded-full bg-[var(--ef-ink)] px-5 py-2.5 text-sm font-medium text-[var(--ef-bg)]"
            >
              <Plus className="h-4 w-4" />
              Create Schedule
            </button>
          </div>
        </div>
      </form>

      {/* Existing Schedules */}
      <section className="space-y-4">
        <h2 className="font-editorial text-2xl text-[var(--ef-ink)]">Active schedules</h2>
        {schedules.length === 0 ? (
          <div className="rounded-2xl border border-dashed border-[var(--ef-border-strong)] py-12 text-center">
            <CalendarClock className="mx-auto h-6 w-6 text-[var(--ef-muted)]" />
            <p className="mt-2 text-sm text-[var(--ef-muted)]">No schedules configured in this project yet.</p>
          </div>
        ) : (
          <div className="divide-y divide-[var(--ef-border)] border-y border-[var(--ef-border)]">
            {schedules.map((sc) => (
              <div key={sc.id} className="flex flex-wrap items-center justify-between gap-4 py-4">
                <div>
                  <div className="flex items-center gap-2">
                    <span className="font-medium text-[var(--ef-ink)]">{sc.name}</span>
                    <span className="rounded-full border border-[var(--ef-border)] px-2 py-0.5 font-mono text-[10px] uppercase text-[var(--ef-muted)]">
                      {sc.paused ? 'paused' : 'active'}
                    </span>
                  </div>
                  <p className="mt-0.5 font-mono text-xs text-[var(--ef-muted)]">
                    {sc.schedule_kind === 'cron' ? sc.cron_expression : `every ${sc.interval_seconds}s`} ({sc.timezone}) ·{' '}
                    {sc.target_kind === 'workflow' ? 'workflow' : sc.job_type} · next:{' '}
                    {sc.next_run_at ? new Date(sc.next_run_at).toLocaleString() : '—'}
                  </p>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={async () => {
                      await triggerSchedule(sc.id);
                      void queryClient.invalidateQueries({ queryKey: ['schedules'] });
                    }}
                    className="inline-flex items-center gap-1 rounded-full border border-[var(--ef-border)] px-3 py-1 font-mono text-xs text-[var(--ef-ink)]"
                  >
                    <Zap className="h-3 w-3 text-[var(--ef-accent)]" />
                    Run now
                  </button>
                  <button
                    type="button"
                    onClick={async () => {
                      if (sc.paused) await resumeSchedule(sc.id);
                      else await pauseSchedule(sc.id);
                      void queryClient.invalidateQueries({ queryKey: ['schedules'] });
                    }}
                    className="inline-flex items-center gap-1 rounded-full border border-[var(--ef-border)] px-3 py-1 font-mono text-xs text-[var(--ef-muted)] hover:text-[var(--ef-ink)]"
                  >
                    {sc.paused ? <Play className="h-3 w-3" /> : <Pause className="h-3 w-3" />}
                    {sc.paused ? 'Resume' : 'Pause'}
                  </button>
                  <button
                    type="button"
                    onClick={async () => {
                      await deleteSchedule(sc.id);
                      void queryClient.invalidateQueries({ queryKey: ['schedules'] });
                    }}
                    className="p-1.5 text-[var(--ef-muted)] hover:text-red-500"
                    aria-label={`Delete ${sc.name}`}
                  >
                    <Trash2 className="h-4 w-4" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}
      </section>
    </div>
  );
}
