import { useEffect, useMemo, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import {
  Bookmark,
  BookOpen,
  Check,
  ChevronLeft,
  ChevronRight,
  Copy,
  Download,
  Pause,
  Play,
  RotateCcw,
  Terminal,
  Upload,
} from 'lucide-react';
import { apiFetch } from '../lib/api';
import { useAuth } from '../lib/auth';
import {
  ARCH_NODES,
  DB_TABLES,
  INTERVIEW_PITCHES,
  JOB_LIFECYCLE_STEPS,
  LAB_GROUPS,
} from '../data/learnData';
import { QUIZ_BANK, type QuizQuestion } from '../data/quizBank';

interface LearnModuleMeta {
  id: string;
  slug: string;
  title: string;
  track: string;
  track_order: number;
  file_path: string;
  read_mins: number;
}

interface LearnProgress {
  completed_modules: string[];
  bookmarked_modules: string[];
  current_module: string;
  notes: Record<string, string>;
  quiz_results: Record<string, { correct: boolean; track: string }>;
  revision_queue: string[];
}

const DEFAULT_PROGRESS: LearnProgress = {
  completed_modules: [],
  bookmarked_modules: [],
  current_module: '00',
  notes: {},
  quiz_results: {},
  revision_queue: [],
};

const STORAGE_KEY = 'eventforge-learn-progress-v1';

const LEARN_TABS = [
  { id: 'overview', to: '/learn', label: 'Overview' },
  { id: 'modules', to: '/learn/modules', label: '83 Modules' },
  { id: 'architecture', to: '/learn/architecture', label: 'Architecture' },
  { id: 'job-lifecycle', to: '/learn/job-lifecycle', label: 'Job Lifecycle' },
  { id: 'database', to: '/learn/database', label: 'Database ER' },
  { id: 'algorithms', to: '/learn/algorithms', label: 'Algorithms' },
  { id: 'labs', to: '/learn/labs', label: 'Labs' },
  { id: 'quizzes', to: '/learn/quizzes', label: 'Quizzes (100)' },
  { id: 'revision', to: '/learn/revision', label: 'Revision' },
  { id: 'interview', to: '/learn/interview', label: 'Interview Prep' },
];

// Safe Markdown renderer (zero dangerouslySetInnerHTML)
function SafeMarkdown({ content }: { content: string }) {
  const [copiedIdx, setCopiedIdx] = useState<number | null>(null);
  const blocks = useMemo(() => {
    const out: Array<{ type: 'code' | 'heading' | 'list' | 'para'; text: string; level?: number; lang?: string }> = [];
    const lines = content.split('\n');
    let i = 0;
    while (i < lines.length) {
      const line = lines[i];
      if (line.trim().startsWith('```')) {
        const lang = line.trim().slice(3).trim();
        const codeLines: string[] = [];
        i++;
        while (i < lines.length && !lines[i].trim().startsWith('```')) {
          codeLines.push(lines[i]);
          i++;
        }
        out.push({ type: 'code', text: codeLines.join('\n'), lang });
        i++;
        continue;
      }
      if (/^#{1,4}\s+/.test(line)) {
        const m = line.match(/^(#{1,4})\s+(.*)$/);
        if (m) {
          out.push({ type: 'heading', level: m[1].length, text: m[2] });
        }
        i++;
        continue;
      }
      if (/^\s*[-*]\s+/.test(line) || /^\s*\d+\.\s+/.test(line)) {
        const items: string[] = [];
        while (i < lines.length && (/^\s*[-*]\s+/.test(lines[i]) || /^\s*\d+\.\s+/.test(lines[i]))) {
          items.push(lines[i].replace(/^\s*([-*]|\d+\.)\s+/, ''));
          i++;
        }
        out.push({ type: 'list', text: items.join('\n') });
        continue;
      }
      if (line.trim() === '') {
        i++;
        continue;
      }
      const paraLines: string[] = [];
      while (
        i < lines.length &&
        lines[i].trim() !== '' &&
        !lines[i].trim().startsWith('```') &&
        !/^#{1,4}\s+/.test(lines[i])
      ) {
        paraLines.push(lines[i]);
        i++;
      }
      out.push({ type: 'para', text: paraLines.join(' ') });
    }
    return out;
  }, [content]);

  return (
    <div className="space-y-4 text-sm leading-relaxed text-[var(--ef-ink)]">
      {blocks.map((b, idx) => {
        if (b.type === 'heading') {
          if (b.level === 1) {
            return (
              <h2 key={idx} className="font-serif text-3xl text-[var(--ef-ink)]">
                {b.text}
              </h2>
            );
          }
          return (
            <h3 key={idx} className="pt-3 font-serif text-xl text-[var(--ef-ink)]">
              {b.text}
            </h3>
          );
        }
        if (b.type === 'code') {
          return (
            <div key={idx} className="relative border border-[var(--ef-border)] bg-[var(--ef-surface)]">
              <div className="flex items-center justify-between border-b border-[var(--ef-border)] px-3 py-1.5 font-mono text-[10px] uppercase text-[var(--ef-ink-muted)]">
                <span>{b.lang || 'code'}</span>
                <button
                  type="button"
                  onClick={() => {
                    void navigator.clipboard.writeText(b.text);
                    setCopiedIdx(idx);
                    setTimeout(() => setCopiedIdx(null), 1500);
                  }}
                  className="inline-flex items-center gap-1 hover:text-[#EA572C]"
                >
                  {copiedIdx === idx ? <Check className="h-3 w-3" /> : <Copy className="h-3 w-3" />}
                  {copiedIdx === idx ? 'Copied' : 'Copy'}
                </button>
              </div>
              <pre className="overflow-x-auto p-3 font-mono text-xs leading-relaxed">{b.text}</pre>
            </div>
          );
        }
        if (b.type === 'list') {
          return (
            <ul key={idx} className="list-disc space-y-1.5 pl-5 text-[var(--ef-ink)]">
              {b.text.split('\n').map((item, j) => (
                <li key={j}>{item}</li>
              ))}
            </ul>
          );
        }
        return (
          <p key={idx} className="text-[var(--ef-ink-muted)]">
            {b.text}
          </p>
        );
      })}
    </div>
  );
}

// Interactive Algorithm Visualizers
function AlgorithmPlayground() {
  // 1. Token Bucket
  const [tbRate, setTbRate] = useState(2);
  const [tbCap, setTbCap] = useState(5);
  const [tbTokens, setTbTokens] = useState(5);
  const [tbLog, setTbLog] = useState<string[]>([]);

  // 2. Exponential Backoff + Full Jitter
  const [baseMs, setBaseMs] = useState(2000);
  const [capMs, setCapMs] = useState(60000);
  const [jitterSeed, setJitterSeed] = useState(1);

  // 3. Weighted Priority Queue
  const [prioCounts, setPrioCounts] = useState({ critical: 3, high: 4, normal: 5, low: 4 });
  const [dispatched, setDispatched] = useState<string[]>([]);

  // 4. DAG Cycle Detection (Kahn)
  const [hasCycle, setHasCycle] = useState(false);

  // 5. Cache Hit / Miss
  const [cacheSet, setCacheSet] = useState<string[]>(['proj-a:stats']);
  const [cacheLog, setCacheLog] = useState<string[]>([]);

  const backoffRows = useMemo(() => {
    return [1, 2, 3, 4, 5].map((attempt) => {
      const exp = Math.min(capMs, baseMs * Math.pow(2, attempt - 1));
      const pseudoRand = ((attempt * 37 + jitterSeed * 19) % 100) / 100;
      const jittered = Math.round(exp * pseudoRand);
      return { attempt, exp, jittered };
    });
  }, [baseMs, capMs, jitterSeed]);

  const dispatchWeighted = () => {
    const order: Array<keyof typeof prioCounts> = ['critical', 'critical', 'high', 'normal', 'low'];
    for (const lane of order) {
      if (prioCounts[lane] > 0) {
        setPrioCounts((prev) => ({ ...prev, [lane]: prev[lane] - 1 }));
        setDispatched((prev) => [...prev.slice(-7), lane]);
        return;
      }
    }
  };

  return (
    <div className="space-y-10">
      {/* 1. Token Bucket */}
      <div className="border border-[var(--ef-border)] p-6 space-y-4">
        <h3 className="font-serif text-2xl">1. Token Bucket Rate Limiter (Valkey Lua)</h3>
        <div className="flex flex-wrap items-center gap-6 text-xs font-mono">
          <label>
            Burst Capacity: {tbCap}
            <input type="range" min={2} max={10} value={tbCap} onChange={(e) => setTbCap(Number(e.target.value))} className="ml-2" />
          </label>
          <label>
            Refill/tick: {tbRate}
            <input type="range" min={1} max={4} value={tbRate} onChange={(e) => setTbRate(Number(e.target.value))} className="ml-2" />
          </label>
          <span className="text-[#EA572C]">Available tokens: {tbTokens}/{tbCap}</span>
        </div>
        <div className="flex gap-2">
          <button
            type="button"
            onClick={() => {
              if (tbTokens >= 1) {
                setTbTokens((t) => t - 1);
                setTbLog((l) => ['200 OK (consumed 1 token)', ...l.slice(0, 4)]);
              } else {
                setTbLog((l) => ['429 Too Many Requests (Retry-After: 1s)', ...l.slice(0, 4)]);
              }
            }}
            className="bg-[var(--ef-ink)] px-3 py-1.5 text-xs text-[var(--ef-bg)] hover:bg-[#EA572C]"
          >
            Send Request
          </button>
          <button
            type="button"
            onClick={() => setTbTokens((t) => Math.min(tbCap, t + tbRate))}
            className="border border-[var(--ef-border)] px-3 py-1.5 text-xs hover:border-[#EA572C]"
          >
            +1s Refill Tick
          </button>
        </div>
        <div className="font-mono text-xs text-[var(--ef-ink-muted)] space-y-1">
          {tbLog.map((line, i) => <div key={i}>{line}</div>)}
        </div>
      </div>

      {/* 2. Exponential Backoff + Full Jitter */}
      <div className="border border-[var(--ef-border)] p-6 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="font-serif text-2xl">2. Exponential Backoff &amp; Full Jitter</h3>
          <button
            type="button"
            onClick={() => setJitterSeed((s) => s + 1)}
            className="border border-[var(--ef-border)] px-3 py-1 text-xs font-mono hover:border-[#EA572C]"
          >
            Re-roll Jitter
          </button>
        </div>
        <div className="flex flex-wrap gap-6 text-xs font-mono">
          <label>
            Initial Delay: {baseMs}ms
            <input type="range" min={500} max={5000} step={500} value={baseMs} onChange={(e) => setBaseMs(Number(e.target.value))} className="ml-2" />
          </label>
          <label>
            Max Cap: {capMs}ms
            <input type="range" min={10000} max={120000} step={10000} value={capMs} onChange={(e) => setCapMs(Number(e.target.value))} className="ml-2" />
          </label>
        </div>
        <div className="space-y-2 font-mono text-xs">
          {backoffRows.map((r) => (
            <div key={r.attempt} className="flex items-center gap-3">
              <span className="w-20 text-[var(--ef-ink-muted)]">Attempt {r.attempt}</span>
              <div className="flex-1 bg-[var(--ef-surface)] h-4 relative">
                <div className="h-4 bg-[#EA572C]/30" style={{ width: `${Math.min(100, (r.exp / capMs) * 100)}%` }} />
                <div className="h-4 bg-[#455B42] absolute top-0 left-0" style={{ width: `${Math.min(100, (r.jittered / capMs) * 100)}%` }} />
              </div>
              <span className="w-44 text-right">jitter={r.jittered}ms / cap={r.exp}ms</span>
            </div>
          ))}
        </div>
      </div>

      {/* 3. Weighted Priority Queue */}
      <div className="border border-[var(--ef-border)] p-6 space-y-4">
        <h3 className="font-serif text-2xl">3. Four-Lane Weighted Priority Queue</h3>
        <div className="flex flex-wrap gap-4 font-mono text-xs">
          {Object.entries(prioCounts).map(([lane, count]) => (
            <span key={lane} className="border border-[var(--ef-border)] px-3 py-1">
              {lane}: {count} waiting
            </span>
          ))}
        </div>
        <div className="flex gap-2">
          <button type="button" onClick={dispatchWeighted} className="bg-[var(--ef-ink)] px-3 py-1.5 text-xs text-[var(--ef-bg)] hover:bg-[#EA572C]">
            Dispatch Next Job
          </button>
          <button type="button" onClick={() => { setPrioCounts({ critical: 3, high: 4, normal: 5, low: 4 }); setDispatched([]); }} className="border border-[var(--ef-border)] px-3 py-1.5 text-xs">
            Reset Backlog
          </button>
        </div>
        <p className="font-mono text-xs text-[var(--ef-ink-muted)]">
          Dispatched order: {dispatched.length ? dispatched.join(' → ') : 'Click Dispatch Next Job'}
        </p>
      </div>

      {/* 4. DAG Kahn Topological Sort & Cycle Detection */}
      <div className="border border-[var(--ef-border)] p-6 space-y-3">
        <div className="flex items-center justify-between">
          <h3 className="font-serif text-2xl">4. DAG Kahn Topological Sort &amp; Cycle Detection</h3>
          <button
            type="button"
            onClick={() => setHasCycle((c) => !c)}
            className="border border-[var(--ef-border)] px-3 py-1 text-xs font-mono hover:border-[#EA572C]"
          >
            {hasCycle ? 'Remove Cycle Edge (D → A)' : 'Inject Cycle Edge (D → A)'}
          </button>
        </div>
        <p className="font-mono text-xs text-[var(--ef-ink-muted)]">
          Graph: Input(A) → [Resize(B), Thumb(C)] → Join(D){hasCycle ? ' → Input(A) [CYCLE!]' : ' → ZIP(E)'}
        </p>
        <p className={`font-mono text-xs ${hasCycle ? 'text-[#EA572C]' : 'text-[#455B42]'}`}>
          {hasCycle
            ? 'Kahn result: REJECTED (HTTP 400) — processed 0/5 nodes; in-degree of A never reaches 0.'
            : 'Kahn topological order: A (in=0) → B, C (parallel, in=0) → D (in=0) → E (in=0). VALID DAG.'}
        </p>
      </div>

      {/* 5. Valkey Cache Hit / Miss & Invalidation */}
      <div className="border border-[var(--ef-border)] p-6 space-y-3">
        <h3 className="font-serif text-2xl">5. Cache-Aside Hit / Miss &amp; Invalidation</h3>
        <div className="flex flex-wrap gap-2">
          {['proj-a:stats', 'proj-b:stats'].map((k) => (
            <button
              key={k}
              type="button"
              onClick={() => {
                if (cacheSet.includes(k)) {
                  setCacheLog((l) => [`GET ${k} → X-Cache: HIT (~0.4ms from Valkey)`, ...l.slice(0, 4)]);
                } else {
                  setCacheSet((s) => [...s, k]);
                  setCacheLog((l) => [`GET ${k} → X-Cache: MISS (~4.2ms Postgres → stored in Valkey)`, ...l.slice(0, 4)]);
                }
              }}
              className="border border-[var(--ef-border)] px-3 py-1.5 text-xs font-mono hover:border-[#EA572C]"
            >
              Read {k}
            </button>
          ))}
          <button
            type="button"
            onClick={() => {
              setCacheSet([]);
              setCacheLog((l) => ['POST /jobs → DEL ef:v1:proj:*:stats (Invalidated)', ...l.slice(0, 4)]);
            }}
            className="bg-[var(--ef-ink)] px-3 py-1.5 text-xs text-[var(--ef-bg)] hover:bg-[#EA572C]"
          >
            Submit Job (Invalidate)
          </button>
        </div>
        <div className="font-mono text-xs text-[var(--ef-ink-muted)] space-y-1">
          {cacheLog.map((l, i) => <div key={i}>{l}</div>)}
        </div>
      </div>
    </div>
  );
}

export function LearnPage({ section = 'overview' }: { section?: string }) {
  const { id: moduleParam } = useParams();
  const navigate = useNavigate();
  const { authenticated } = useAuth();

  const [progress, setProgress] = useState<LearnProgress>(() => {
    try {
      const saved = window.localStorage.getItem(STORAGE_KEY);
      return saved ? { ...DEFAULT_PROGRESS, ...JSON.parse(saved) } : DEFAULT_PROGRESS;
    } catch {
      return DEFAULT_PROGRESS;
    }
  });

  const [search, setSearch] = useState('');
  const [selectedArchId, setSelectedArchId] = useState(ARCH_NODES[0].id);
  const [lifeStep, setLifeStep] = useState(0);
  const [lifePlaying, setLifePlaying] = useState(false);
  const [lifeSpeed, setLifeSpeed] = useState(1800);
  const [selectedTable, setSelectedTable] = useState(DB_TABLES[0].name);
  const [quizTrack, setQuizTrack] = useState('All');
  const [quizLevel, setQuizLevel] = useState('All');
  const [quizIdx, setQuizIdx] = useState(0);
  const [pickedOption, setPickedOption] = useState<number | null>(null);

  const modulesQuery = useQuery({
    queryKey: ['learn-modules'],
    queryFn: () => apiFetch<{ total: number; modules: LearnModuleMeta[] }>('/api/v1/learn/modules'),
  });

  const activeModuleId = moduleParam || progress.current_module || '00';
  const moduleDetailQuery = useQuery({
    queryKey: ['learn-module', activeModuleId],
    queryFn: () => apiFetch<{ module: LearnModuleMeta; content: string }>(`/api/v1/learn/modules/${activeModuleId}`),
    enabled: section === 'module-detail',
  });

  // Load persisted backend progress when signed in
  useEffect(() => {
    if (!authenticated) return;
    apiFetch<{ persisted: boolean; progress: LearnProgress }>('/api/v1/learn/progress')
      .then((res) => {
        if (res.persisted && res.progress) {
          setProgress((prev) => ({
            ...prev,
            ...res.progress,
            completed_modules: Array.from(new Set([...prev.completed_modules, ...(res.progress.completed_modules ?? [])])),
            bookmarked_modules: Array.from(new Set([...prev.bookmarked_modules, ...(res.progress.bookmarked_modules ?? [])])),
          }));
        }
      })
      .catch(() => {});
  }, [authenticated]);

  const persistProgress = (next: LearnProgress) => {
    setProgress(next);
    try {
      window.localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
    } catch {
      // ignore quota errors
    }
    if (authenticated) {
      void apiFetch('/api/v1/learn/progress', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(next),
      }).catch(() => {});
    }
  };

  useEffect(() => {
    if (!lifePlaying) return;
    const timer = window.setInterval(() => {
      setLifeStep((s) => (s + 1 >= JOB_LIFECYCLE_STEPS.length ? 0 : s + 1));
    }, lifeSpeed);
    return () => window.clearInterval(timer);
  }, [lifePlaying, lifeSpeed]);

  const modules = useMemo(() => modulesQuery.data?.modules ?? [], [modulesQuery.data?.modules]);
  const tracks = useMemo(() => {
    const map = new Map<string, LearnModuleMeta[]>();
    for (const m of modules) {
      const list = map.get(m.track) ?? [];
      list.push(m);
      map.set(m.track, list);
    }
    return Array.from(map.entries());
  }, [modules]);

  const filteredModules = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return modules;
    return modules.filter(
      (m) =>
        m.id.includes(q) ||
        m.title.toLowerCase().includes(q) ||
        m.track.toLowerCase().includes(q)
    );
  }, [modules, search]);

  const quizPool: QuizQuestion[] = useMemo(() => {
    if (section === 'revision') {
      return QUIZ_BANK.filter((q) => progress.revision_queue.includes(q.id));
    }
    return QUIZ_BANK.filter(
      (q) =>
        (quizTrack === 'All' || q.track === quizTrack) &&
        (quizLevel === 'All' || q.level === quizLevel)
    );
  }, [section, quizTrack, quizLevel, progress.revision_queue]);

  const currentQ = quizPool[quizIdx % Math.max(1, quizPool.length)];
  const selectedArch = ARCH_NODES.find((n) => n.id === selectedArchId) ?? ARCH_NODES[0];
  const currentLife = JOB_LIFECYCLE_STEPS[lifeStep] ?? JOB_LIFECYCLE_STEPS[0];
  const currentTable = DB_TABLES.find((t) => t.name === selectedTable) ?? DB_TABLES[0];

  const completionPct = modules.length ? Math.round((progress.completed_modules.length / modules.length) * 100) : 0;

  return (
    <div className="mx-auto max-w-6xl space-y-10 px-4 py-10 sm:px-6">
      {/* Header */}
      <header className="space-y-6 border-b border-[var(--ef-border)] pb-8">
        <div className="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
          <div>
            <p className="font-mono text-xs uppercase tracking-[0.2em] text-[var(--ef-ink-muted)]">
              Interactive Engineering Curriculum · 83 Modules · 12 Tracks
            </p>
            <h1 className="mt-2 font-serif text-4xl tracking-tight text-[var(--ef-ink)] sm:text-5xl">
              Master <em className="italic text-[#EA572C]">EventForge</em> inside out
            </h1>
          </div>
          <div className="flex flex-wrap items-center gap-3 font-mono text-xs">
            <span className="text-[var(--ef-ink-muted)]">
              Progress: <strong className="text-[var(--ef-ink)]">{progress.completed_modules.length}/{modules.length || 83}</strong> ({completionPct}%)
            </span>
            <Link
              to={`/learn/modules/${progress.current_module || '00'}`}
              className="bg-[var(--ef-ink)] px-3.5 py-2 text-[var(--ef-bg)] transition hover:bg-[#EA572C]"
            >
              Resume Module {progress.current_module || '00'}
            </Link>
          </div>
        </div>

        {/* Sub-tabs */}
        <nav className="flex flex-wrap gap-2" aria-label="Learning Centre navigation">
          {LEARN_TABS.map((t) => {
            const active =
              (section === 'module-detail' && t.id === 'modules') ||
              section === t.id;
            return (
              <Link
                key={t.id}
                to={t.to}
                className={`px-3 py-1.5 text-xs transition ${
                  active
                    ? 'bg-[var(--ef-ink)] text-[var(--ef-bg)]'
                    : 'border border-[var(--ef-border)] text-[var(--ef-ink-muted)] hover:border-[#EA572C] hover:text-[var(--ef-ink)]'
                }`}
              >
                {t.label}
              </Link>
            );
          })}
        </nav>
      </header>

      {/* SECTION: OVERVIEW */}
      {section === 'overview' && (
        <div className="space-y-10">
          <div className="flex flex-wrap items-baseline justify-between gap-6 border-b border-[var(--ef-border)] pb-8">
            <div className="flex flex-wrap gap-x-10 gap-y-4">
              <div>
                <span className="block font-mono text-[11px] uppercase text-[var(--ef-ink-muted)]">Completed</span>
                <span className="font-serif text-3xl">{progress.completed_modules.length} / {modules.length || 83}</span>
              </div>
              <div>
                <span className="block font-mono text-[11px] uppercase text-[var(--ef-ink-muted)]">Bookmarked</span>
                <span className="font-serif text-3xl">{progress.bookmarked_modules.length}</span>
              </div>
              <div>
                <span className="block font-mono text-[11px] uppercase text-[var(--ef-ink-muted)]">Quizzes Answered</span>
                <span className="font-serif text-3xl">{Object.keys(progress.quiz_results).length} / 100</span>
              </div>
              <div>
                <span className="block font-mono text-[11px] uppercase text-[var(--ef-ink-muted)]">Revision Queue</span>
                <span className="font-serif text-3xl text-[#EA572C]">{progress.revision_queue.length}</span>
              </div>
            </div>
            <div className="flex gap-2">
              <button
                type="button"
                onClick={() => {
                  const blob = new Blob([JSON.stringify(progress, null, 2)], { type: 'application/json' });
                  const url = URL.createObjectURL(blob);
                  const a = document.createElement('a');
                  a.href = url;
                  a.download = 'eventforge-learning-progress.json';
                  a.click();
                  URL.revokeObjectURL(url);
                }}
                className="inline-flex items-center gap-1.5 border border-[var(--ef-border)] px-3 py-1.5 text-xs hover:border-[#EA572C]"
              >
                <Download className="h-3.5 w-3.5" /> Export Progress
              </button>
              <label className="inline-flex cursor-pointer items-center gap-1.5 border border-[var(--ef-border)] px-3 py-1.5 text-xs hover:border-[#EA572C]">
                <Upload className="h-3.5 w-3.5" /> Import JSON
                <input
                  type="file"
                  accept="application/json"
                  className="hidden"
                  onChange={(e) => {
                    const file = e.target.files?.[0];
                    if (!file) return;
                    void file.text().then((txt) => {
                      try {
                        persistProgress({ ...DEFAULT_PROGRESS, ...JSON.parse(txt) });
                      } catch {
                        // ignore invalid json
                      }
                    });
                  }}
                />
              </label>
            </div>
          </div>

          <section className="space-y-4">
            <h2 className="font-serif text-2xl">12 Engineering Tracks</h2>
            <div className="divide-y divide-[var(--ef-border)] border-y border-[var(--ef-border)]">
              {tracks.map(([trackName, list]) => {
                const done = list.filter((m) => progress.completed_modules.includes(m.id)).length;
                return (
                  <div key={trackName} className="flex flex-col gap-2 py-4 sm:flex-row sm:items-center sm:justify-between">
                    <div>
                      <h3 className="font-medium text-[var(--ef-ink)]">{trackName}</h3>
                      <p className="font-mono text-xs text-[var(--ef-ink-muted)]">
                        Modules {list[0]?.id}–{list[list.length - 1]?.id} · {list.length} lessons
                      </p>
                    </div>
                    <div className="flex items-center gap-4">
                      <span className="font-mono text-xs text-[#455B42]">{done}/{list.length} done</span>
                      <Link
                        to={`/learn/modules/${list[0]?.id ?? '00'}`}
                        className="border border-[var(--ef-border)] px-3 py-1 text-xs hover:border-[#EA572C]"
                      >
                        Start Track
                      </Link>
                    </div>
                  </div>
                );
              })}
            </div>
          </section>
        </div>
      )}

      {/* SECTION: 83 MODULES LIST */}
      {section === 'modules' && (
        <div className="space-y-6">
          <input
            type="search"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Filter 83 modules by number, topic, or track (e.g. outbox, rust, kafka, k8s)..."
            className="w-full border border-[var(--ef-border)] bg-[var(--ef-surface)] px-4 py-2.5 text-sm"
          />
          <div className="divide-y divide-[var(--ef-border)] border-y border-[var(--ef-border)]">
            {filteredModules.map((m) => {
              const done = progress.completed_modules.includes(m.id);
              const bookmarked = progress.bookmarked_modules.includes(m.id);
              return (
                <Link
                  key={m.id}
                  to={`/learn/modules/${m.id}`}
                  className="flex items-center justify-between gap-4 py-3 transition hover:bg-[var(--ef-surface)] px-2"
                >
                  <div className="min-w-0">
                    <div className="flex items-center gap-3">
                      <span className="font-mono text-xs text-[#EA572C]">{m.id}</span>
                      <span className="truncate font-medium text-[var(--ef-ink)]">{m.title}</span>
                    </div>
                    <p className="font-mono text-[11px] text-[var(--ef-ink-muted)]">
                      {m.track} · {m.read_mins} min · {m.file_path}
                    </p>
                  </div>
                  <div className="flex items-center gap-2 font-mono text-xs">
                    {bookmarked && <Bookmark className="h-3.5 w-3.5 text-[#EA572C]" />}
                    {done && <span className="text-[#455B42]">✓ Done</span>}
                  </div>
                </Link>
              );
            })}
          </div>
        </div>
      )}

      {/* SECTION: MODULE READER */}
      {section === 'module-detail' && (
        <div className="space-y-6">
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--ef-border)] pb-4">
            <Link to="/learn/modules" className="inline-flex items-center gap-1 text-xs font-mono text-[var(--ef-ink-muted)] hover:text-[#EA572C]">
              <ChevronLeft className="h-4 w-4" /> All 83 Modules
            </Link>
            <div className="flex flex-wrap items-center gap-2">
              <button
                type="button"
                onClick={() => {
                  const has = progress.bookmarked_modules.includes(activeModuleId);
                  persistProgress({
                    ...progress,
                    current_module: activeModuleId,
                    bookmarked_modules: has
                      ? progress.bookmarked_modules.filter((x) => x !== activeModuleId)
                      : [...progress.bookmarked_modules, activeModuleId],
                  });
                }}
                className="inline-flex items-center gap-1.5 border border-[var(--ef-border)] px-3 py-1.5 text-xs hover:border-[#EA572C]"
              >
                <Bookmark className="h-3.5 w-3.5" />
                {progress.bookmarked_modules.includes(activeModuleId) ? 'Bookmarked' : 'Bookmark'}
              </button>
              <button
                type="button"
                onClick={() => {
                  const has = progress.completed_modules.includes(activeModuleId);
                  persistProgress({
                    ...progress,
                    current_module: activeModuleId,
                    completed_modules: has
                      ? progress.completed_modules.filter((x) => x !== activeModuleId)
                      : [...progress.completed_modules, activeModuleId],
                  });
                }}
                className="inline-flex items-center gap-1.5 bg-[var(--ef-ink)] px-3.5 py-1.5 text-xs text-[var(--ef-bg)] hover:bg-[#455B42]"
              >
                <BookOpen className="h-3.5 w-3.5" />
                {progress.completed_modules.includes(activeModuleId) ? 'Completed ✓' : 'Mark Complete'}
              </button>
            </div>
          </div>

          {moduleDetailQuery.data ? (
            <div className="space-y-8">
              <p className="font-mono text-xs text-[var(--ef-ink-muted)]">
                Track: {moduleDetailQuery.data.module.track} · Source: {moduleDetailQuery.data.module.file_path}
              </p>
              <SafeMarkdown content={moduleDetailQuery.data.content} />

              {/* Personal Notes */}
              <div className="border-t border-[var(--ef-border)] pt-6 space-y-2">
                <label className="block font-mono text-xs uppercase text-[var(--ef-ink-muted)]">
                  Personal Study Notes (saved {authenticated ? 'to PostgreSQL' : 'locally'})
                </label>
                <textarea
                  rows={3}
                  value={progress.notes[activeModuleId] ?? ''}
                  onChange={(e) =>
                    persistProgress({
                      ...progress,
                      current_module: activeModuleId,
                      notes: { ...progress.notes, [activeModuleId]: e.target.value },
                    })
                  }
                  placeholder="Write your own takeaways or questions for this module..."
                  className="w-full border border-[var(--ef-border)] bg-[var(--ef-surface)] p-3 text-sm"
                />
              </div>

              {/* Prev / Next */}
              <div className="flex items-center justify-between border-t border-[var(--ef-border)] pt-4">
                {Number(activeModuleId) > 0 ? (
                  <button
                    type="button"
                    onClick={() => navigate(`/learn/modules/${String(Number(activeModuleId) - 1).padStart(2, '0')}`)}
                    className="inline-flex items-center gap-1 text-xs font-mono hover:text-[#EA572C]"
                  >
                    <ChevronLeft className="h-4 w-4" /> Previous Module
                  </button>
                ) : <span />}
                {Number(activeModuleId) < 82 && (
                  <button
                    type="button"
                    onClick={() => navigate(`/learn/modules/${String(Number(activeModuleId) + 1).padStart(2, '0')}`)}
                    className="inline-flex items-center gap-1 text-xs font-mono hover:text-[#EA572C]"
                  >
                    Next Module <ChevronRight className="h-4 w-4" />
                  </button>
                )}
              </div>
            </div>
          ) : (
            <p className="text-sm text-[var(--ef-ink-muted)]">Loading module {activeModuleId}…</p>
          )}
        </div>
      )}

      {/* SECTION: INTERACTIVE ARCHITECTURE MAP */}
      {section === 'architecture' && (
        <div className="grid gap-8 lg:grid-cols-[1.2fr,1fr]">
          <div className="space-y-3">
            <h2 className="font-serif text-2xl">Click any EventForge component</h2>
            <div className="grid gap-2 sm:grid-cols-2">
              {ARCH_NODES.map((n) => (
                <button
                  key={n.id}
                  type="button"
                  onClick={() => setSelectedArchId(n.id)}
                  className={`border p-3 text-left transition ${
                    selectedArchId === n.id
                      ? 'border-[#EA572C] bg-[var(--ef-surface)]'
                      : 'border-[var(--ef-border)] hover:border-[var(--ef-ink)]'
                  }`}
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-sm font-medium">{n.name}</span>
                    <span className="font-mono text-[10px] uppercase text-[var(--ef-ink-muted)]">
                      {n.optional ? 'Optional' : 'Core'}
                    </span>
                  </div>
                  <p className="mt-1 line-clamp-2 text-xs text-[var(--ef-ink-muted)]">{n.summary}</p>
                </button>
              ))}
            </div>
          </div>

          <aside className="border border-[var(--ef-border)] bg-[var(--ef-surface)] p-6 space-y-4">
            <div>
              <span className="font-mono text-[10px] uppercase tracking-wider text-[#EA572C]">
                {selectedArch.optional ? 'Optional Profile Component' : 'Core System Component'}
              </span>
              <h3 className="mt-1 font-serif text-3xl">{selectedArch.name}</h3>
            </div>
            <p className="text-sm text-[var(--ef-ink)]">{selectedArch.summary}</p>
            <div className="space-y-2 text-xs">
              <p><strong>Why it exists:</strong> {selectedArch.why}</p>
              <p><strong>Ports / Protocol:</strong> <span className="font-mono">{selectedArch.ports}</span></p>
              <p><strong>Source files:</strong> <span className="font-mono">{selectedArch.files.join(', ')}</span></p>
              <p><strong>Failure behavior:</strong> {selectedArch.failureBehavior}</p>
              <p><strong>Interview Question:</strong> <em>{selectedArch.interviewQ}</em></p>
            </div>
            <div className="flex flex-wrap gap-2 pt-2">
              {selectedArch.modules.map((m) => (
                <Link
                  key={m}
                  to={`/learn/modules/${m}`}
                  className="border border-[var(--ef-border)] px-2.5 py-1 font-mono text-xs hover:border-[#EA572C]"
                >
                  Module {m}
                </Link>
              ))}
            </div>
          </aside>
        </div>
      )}

      {/* SECTION: 18-STEP INTERACTIVE JOB LIFECYCLE */}
      {section === 'job-lifecycle' && (
        <div className="space-y-6">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <h2 className="font-serif text-2xl">18-Step End-to-End Job Lifecycle</h2>
              <p className="text-xs text-[var(--ef-ink-muted)]">
                Conceptual educational walkthrough tied to real EventForge functions. For live runs, open <Link to="/jobs" className="underline">Job History</Link>.
              </p>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <button type="button" onClick={() => setLifeStep((s) => Math.max(0, s - 1))} className="border border-[var(--ef-border)] px-2.5 py-1.5 text-xs">Prev</button>
              <button type="button" onClick={() => setLifePlaying((p) => !p)} className="inline-flex items-center gap-1 bg-[var(--ef-ink)] px-3 py-1.5 text-xs text-[var(--ef-bg)]">
                {lifePlaying ? <Pause className="h-3.5 w-3.5" /> : <Play className="h-3.5 w-3.5" />}
                {lifePlaying ? 'Pause' : 'Play'}
              </button>
              <button type="button" onClick={() => setLifeStep((s) => Math.min(JOB_LIFECYCLE_STEPS.length - 1, s + 1))} className="border border-[var(--ef-border)] px-2.5 py-1.5 text-xs">Next</button>
              <button type="button" onClick={() => { setLifePlaying(false); setLifeStep(0); }} className="border border-[var(--ef-border)] px-2.5 py-1.5 text-xs"><RotateCcw className="h-3.5 w-3.5" /></button>
              <select value={lifeSpeed} onChange={(e) => setLifeSpeed(Number(e.target.value))} className="border border-[var(--ef-border)] bg-[var(--ef-bg)] px-2 py-1.5 font-mono text-xs">
                <option value={2500}>0.7x</option>
                <option value={1800}>1.0x</option>
                <option value={900}>2.0x</option>
              </select>
            </div>
          </div>

          <div className="flex flex-wrap gap-1.5">
            {JOB_LIFECYCLE_STEPS.map((st, idx) => (
              <button
                key={st.step}
                type="button"
                onClick={() => setLifeStep(idx)}
                className={`h-8 w-8 font-mono text-xs transition ${
                  idx === lifeStep
                    ? 'bg-[#EA572C] text-white'
                    : idx < lifeStep
                      ? 'bg-[#455B42]/20 text-[#455B42]'
                      : 'border border-[var(--ef-border)] text-[var(--ef-ink-muted)]'
                }`}
              >
                {st.step}
              </button>
            ))}
          </div>

          <div className="border border-[var(--ef-border)] bg-[var(--ef-surface)] p-6 space-y-4">
            <div className="flex flex-wrap items-baseline justify-between gap-2">
              <span className="font-mono text-xs uppercase text-[#EA572C]">Step {currentLife.step} of 18 · {currentLife.actor}</span>
              <span className="font-mono text-xs text-[var(--ef-ink-muted)]">{currentLife.file}</span>
            </div>
            <h3 className="font-serif text-3xl">{currentLife.title}</h3>
            <p className="text-sm">{currentLife.explanation}</p>
            <div className="border border-[var(--ef-border)] bg-[var(--ef-bg)] p-3 font-mono text-xs">
              <div><strong>Function:</strong> {currentLife.fn}</div>
              <div className="mt-1 text-[var(--ef-ink-muted)]">{currentLife.payload}</div>
            </div>
            <div className="grid gap-4 sm:grid-cols-2 text-xs">
              <div className="border-l-2 border-[#EA572C] pl-3">
                <strong>Failure Possibility:</strong> {currentLife.failureMode}
              </div>
              <div className="border-l-2 border-[#455B42] pl-3">
                <strong>Recovery Strategy:</strong> {currentLife.recovery}
              </div>
            </div>
          </div>
        </div>
      )}

      {/* SECTION: DATABASE ER EXPLORER */}
      {section === 'database' && (
        <div className="grid gap-8 lg:grid-cols-[1fr,1.4fr]">
          <div className="space-y-2">
            <h2 className="font-serif text-2xl">PostgreSQL Schema (v1–v6)</h2>
            {DB_TABLES.map((t) => (
              <button
                key={t.name}
                type="button"
                onClick={() => setSelectedTable(t.name)}
                className={`block w-full border px-3 py-2.5 text-left font-mono text-xs transition ${
                  selectedTable === t.name
                    ? 'border-[#EA572C] bg-[var(--ef-surface)] text-[var(--ef-ink)]'
                    : 'border-[var(--ef-border)] text-[var(--ef-ink-muted)]'
                }`}
              >
                {t.name} <span className="float-right opacity-60">mig {t.migration}</span>
              </button>
            ))}
          </div>
          <div className="border border-[var(--ef-border)] bg-[var(--ef-surface)] p-6 space-y-4">
            <h3 className="font-serif text-3xl">{currentTable.name}</h3>
            <p className="text-sm text-[var(--ef-ink-muted)]">{currentTable.purpose}</p>
            <div className="space-y-2 font-mono text-xs">
              <div><strong>Primary Key:</strong> {currentTable.pk}</div>
              <div><strong>Foreign Keys:</strong> {currentTable.fks.length ? currentTable.fks.join(' · ') : 'None'}</div>
              <div><strong>Indexes / Constraints:</strong> {currentTable.indexes.join(' · ')}</div>
            </div>
            <div className="border border-[var(--ef-border)] bg-[var(--ef-bg)] p-3">
              <div className="mb-1 font-mono text-[10px] uppercase text-[var(--ef-ink-muted)]">
                Read-only illustrative psql query (run in your terminal)
              </div>
              <pre className="overflow-x-auto font-mono text-xs">{currentTable.sampleSQL}</pre>
            </div>
          </div>
        </div>
      )}

      {/* SECTION: ALGORITHMS */}
      {section === 'algorithms' && <AlgorithmPlayground />}

      {/* SECTION: INFRASTRUCTURE LINK */}
      {section === 'infrastructure' && (
        <div className="space-y-4 border border-[var(--ef-border)] p-6">
          <h2 className="font-serif text-3xl">Optional Cloud-Native Infrastructure Profiles</h2>
          <p className="text-sm text-[var(--ef-ink-muted)]">
            EventForge runs on a 16 GB laptop by isolating optional profiles (`cache`, `streaming`, `monitoring`, `tracing`, `aws`, `kubernetes`). Inspect live health on the Infrastructure page or study modules 59–82.
          </p>
          <div className="flex flex-wrap gap-3">
            <Link to="/infrastructure" className="bg-[var(--ef-ink)] px-4 py-2 text-xs text-[var(--ef-bg)] hover:bg-[#EA572C]">
              Open Live Infrastructure Status
            </Link>
            <Link to="/learn/modules/59" className="border border-[var(--ef-border)] px-4 py-2 text-xs hover:border-[#EA572C]">
              Start Module 59 (Valkey)
            </Link>
          </div>
        </div>
      )}

      {/* SECTION: HANDS-ON LABS */}
      {section === 'labs' && (
        <div className="space-y-6">
          <p className="text-sm text-[var(--ef-ink-muted)]">
            All commands below are safe local terminal exercises. Browser-based arbitrary shell execution is intentionally disabled for security.
          </p>
          <div className="divide-y divide-[var(--ef-border)] border-y border-[var(--ef-border)]">
            {LAB_GROUPS.map((g) => (
              <div key={g.title} className="py-5 space-y-3">
                <div className="flex items-center justify-between">
                  <h3 className="font-serif text-2xl">{g.title}</h3>
                  <span className="font-mono text-xs text-[var(--ef-ink-muted)]">{g.file}</span>
                </div>
                <div className="flex flex-wrap gap-2">
                  {g.commands.map((cmd) => (
                    <button
                      key={cmd}
                      type="button"
                      onClick={() => void navigator.clipboard.writeText(cmd)}
                      className="inline-flex items-center gap-2 border border-[var(--ef-border)] bg-[var(--ef-surface)] px-3 py-1.5 font-mono text-xs hover:border-[#EA572C]"
                      title="Click to copy terminal command"
                    >
                      <Terminal className="h-3.5 w-3.5 text-[#EA572C]" />
                      {cmd}
                    </button>
                  ))}
                </div>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* SECTION: QUIZZES & REVISION */}
      {(section === 'quizzes' || section === 'revision') && (
        <div className="space-y-6">
          {section === 'quizzes' && (
            <div className="flex flex-wrap items-center gap-3">
              <select
                value={quizTrack}
                onChange={(e) => { setQuizTrack(e.target.value); setQuizIdx(0); setPickedOption(null); }}
                className="border border-[var(--ef-border)] bg-[var(--ef-surface)] px-3 py-1.5 text-xs"
              >
                <option value="All">All 12 Tracks (100 Qs)</option>
                {Array.from(new Set(QUIZ_BANK.map((q) => q.track))).map((tr) => (
                  <option key={tr} value={tr}>{tr}</option>
                ))}
              </select>
              <select
                value={quizLevel}
                onChange={(e) => { setQuizLevel(e.target.value); setQuizIdx(0); setPickedOption(null); }}
                className="border border-[var(--ef-border)] bg-[var(--ef-surface)] px-3 py-1.5 text-xs"
              >
                <option value="All">All Levels</option>
                <option value="beginner">Beginner</option>
                <option value="intermediate">Intermediate</option>
                <option value="advanced">Advanced</option>
              </select>
              <span className="font-mono text-xs text-[var(--ef-ink-muted)]">
                Showing {quizPool.length} questions · {progress.revision_queue.length} in revision queue
              </span>
            </div>
          )}

          {!currentQ ? (
            <div className="border border-dashed border-[var(--ef-border)] p-8 text-center text-sm text-[var(--ef-ink-muted)]">
              {section === 'revision'
                ? 'Your revision queue is empty! Incorrect quiz answers automatically appear here for spaced review.'
                : 'No questions match the selected filter.'}
            </div>
          ) : (
            <div className="border border-[var(--ef-border)] bg-[var(--ef-surface)] p-6 space-y-5">
              <div className="flex items-center justify-between font-mono text-xs text-[var(--ef-ink-muted)]">
                <span>{currentQ.track} · <strong className="uppercase">{currentQ.level}</strong></span>
                <span>Question {(quizIdx % quizPool.length) + 1} / {quizPool.length}</span>
              </div>
              <h3 className="font-serif text-2xl">{currentQ.question}</h3>
              <div className="space-y-2">
                {currentQ.options.map((opt, i) => {
                  const answered = pickedOption !== null;
                  const isCorrect = i === currentQ.answer;
                  const isPicked = i === pickedOption;
                  let cls = 'border-[var(--ef-border)] hover:border-[#EA572C]';
                  if (answered && isCorrect) cls = 'border-[#455B42] bg-[#455B42]/10 text-[#455B42]';
                  else if (answered && isPicked && !isCorrect) cls = 'border-[#EA572C] bg-[#EA572C]/10 text-[#EA572C]';
                  return (
                    <button
                      key={i}
                      type="button"
                      disabled={answered}
                      onClick={() => {
                        setPickedOption(i);
                        const correct = i === currentQ.answer;
                        const nextRev = correct
                          ? progress.revision_queue.filter((id) => id !== currentQ.id)
                          : Array.from(new Set([...progress.revision_queue, currentQ.id]));
                        persistProgress({
                          ...progress,
                          quiz_results: { ...progress.quiz_results, [currentQ.id]: { correct, track: currentQ.track } },
                          revision_queue: nextRev,
                        });
                      }}
                      className={`block w-full border px-4 py-3 text-left text-sm transition ${cls}`}
                    >
                      <span className="mr-3 font-mono text-xs">{String.fromCharCode(65 + i)}.</span>
                      {opt}
                    </button>
                  );
                })}
              </div>

              {pickedOption !== null && (
                <div className="space-y-2 border-t border-[var(--ef-border)] pt-4 text-xs">
                  <p className="text-[#455B42]"><strong>Explanation:</strong> {currentQ.explanation}</p>
                  <p className="text-[var(--ef-ink-muted)]"><strong>Common Mistake:</strong> {currentQ.mistake}</p>
                  <button
                    type="button"
                    onClick={() => { setQuizIdx((x) => x + 1); setPickedOption(null); }}
                    className="mt-2 bg-[var(--ef-ink)] px-4 py-2 text-xs text-[var(--ef-bg)] hover:bg-[#EA572C]"
                  >
                    Next Question →
                  </button>
                </div>
              )}
            </div>
          )}
        </div>
      )}

      {/* SECTION: INTERVIEW PREP */}
      {section === 'interview' && (
        <div className="space-y-6">
          <p className="text-sm text-[var(--ef-ink-muted)]">
            Grounded strictly in EventForge&apos;s real implementation and verified measurements—no invented scale claims.
          </p>
          <div className="space-y-4">
            {INTERVIEW_PITCHES.map((p) => (
              <div key={p.duration} className="border border-[var(--ef-border)] bg-[var(--ef-surface)] p-6 space-y-2">
                <h3 className="font-serif text-2xl text-[#EA572C]">{p.duration}</h3>
                <p className="whitespace-pre-line text-sm leading-relaxed text-[var(--ef-ink)]">{p.text}</p>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}
