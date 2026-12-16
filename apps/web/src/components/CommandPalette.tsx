import { useEffect, useMemo, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  Activity,
  BookOpen,
  Cpu,
  FlaskConical,
  History,
  Home,
  Moon,
  Play,
  Search,
  Sun,
} from 'lucide-react';
import { AnimatePresence, motion } from 'motion/react';

interface CommandItem {
  id: string;
  label: string;
  section: string;
  hint?: string;
  icon: React.ReactNode;
  action: () => void;
}

interface CommandPaletteProps {
  open: boolean;
  onClose: () => void;
  theme: 'light' | 'dark';
  onToggleTheme: () => void;
  onRunDemo: () => void;
}

export function CommandPalette({
  open,
  onClose,
  theme,
  onToggleTheme,
  onRunDemo,
}: CommandPaletteProps) {
  const navigate = useNavigate();
  const [query, setQuery] = useState('');
  const [activeIndex, setActiveIndex] = useState(0);

  const items: CommandItem[] = useMemo(
    () => [
      {
        id: 'nav-home',
        label: 'Overview & Editorial Home',
        section: 'Navigate',
        hint: '/',
        icon: <Home className="h-4 w-4" />,
        action: () => navigate('/'),
      },
      {
        id: 'nav-workspace',
        label: 'Open Workspace',
        section: 'Navigate',
        hint: '/workspace',
        icon: <Activity className="h-4 w-4" />,
        action: () => navigate('/workspace'),
      },
      {
        id: 'nav-batches',
        label: 'Batch Processing',
        section: 'Navigate',
        hint: '/batches',
        icon: <FlaskConical className="h-4 w-4" />,
        action: () => navigate('/batches'),
      },
      {
        id: 'nav-datasets',
        label: 'Dataset Inspection (Rust)',
        section: 'Navigate',
        hint: '/datasets',
        icon: <Search className="h-4 w-4" />,
        action: () => navigate('/datasets'),
      },
      {
        id: 'nav-perf-lab',
        label: 'Go vs Rust Performance Lab',
        section: 'Navigate',
        hint: '/perf-lab',
        icon: <Activity className="h-4 w-4" />,
        action: () => navigate('/perf-lab'),
      },
      {
        id: 'nav-dead-letters',
        label: 'Dead Letters & Replay',
        section: 'Navigate',
        hint: '/dead-letters',
        icon: <History className="h-4 w-4" />,
        action: () => navigate('/dead-letters'),
      },
      {
        id: 'nav-playground',
        label: 'Job Creation Playground',
        section: 'Navigate',
        hint: '/playground',
        icon: <FlaskConical className="h-4 w-4" />,
        action: () => navigate('/playground'),
      },
      {
        id: 'nav-jobs',
        label: 'Job History',
        section: 'Navigate',
        hint: '/jobs',
        icon: <History className="h-4 w-4" />,
        action: () => navigate('/jobs'),
      },
      {
        id: 'nav-workers',
        label: 'Registered Workers',
        section: 'Navigate',
        hint: '/workers',
        icon: <Cpu className="h-4 w-4" />,
        action: () => navigate('/workers'),
      },
      {
        id: 'nav-docs',
        label: 'API & Lifecycle Documentation',
        section: 'Navigate',
        hint: '/docs',
        icon: <BookOpen className="h-4 w-4" />,
        action: () => navigate('/docs'),
      },
      {
        id: 'act-demo',
        label: 'Run a Live Demo Image Resize Job',
        section: 'Actions',
        hint: 'POST /api/v1/demo',
        icon: <Play className="h-4 w-4 text-[var(--ef-accent)]" />,
        action: () => onRunDemo(),
      },
      {
        id: 'act-resize',
        label: 'New Image Resize Job',
        section: 'Actions',
        hint: 'image.resize',
        icon: <FlaskConical className="h-4 w-4" />,
        action: () => navigate('/playground?type=image.resize'),
      },
      {
        id: 'act-convert',
        label: 'New Image Conversion Job',
        section: 'Actions',
        hint: 'image.convert',
        icon: <FlaskConical className="h-4 w-4" />,
        action: () => navigate('/playground?type=image.convert'),
      },
      {
        id: 'act-checksum',
        label: 'New File Checksum Job',
        section: 'Actions',
        hint: 'file.checksum',
        icon: <FlaskConical className="h-4 w-4" />,
        action: () => navigate('/playground?type=file.checksum'),
      },
      {
        id: 'act-theme',
        label: theme === 'light' ? 'Switch to Dark Ink Theme' : 'Switch to Warm Paper Theme',
        section: 'Preferences',
        icon: theme === 'light' ? <Moon className="h-4 w-4" /> : <Sun className="h-4 w-4" />,
        action: () => onToggleTheme(),
      },
    ],
    [navigate, onRunDemo, onToggleTheme, theme],
  );

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return items;
    return items.filter(
      (i) =>
        i.label.toLowerCase().includes(q) ||
        i.section.toLowerCase().includes(q) ||
        (i.hint && i.hint.toLowerCase().includes(q)),
    );
  }, [items, query]);

  useEffect(() => {
    setActiveIndex(0);
  }, [query, open]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        onClose();
      } else if (e.key === 'ArrowDown') {
        e.preventDefault();
        setActiveIndex((idx) => (filtered.length ? (idx + 1) % filtered.length : 0));
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        setActiveIndex((idx) =>
          filtered.length ? (idx - 1 + filtered.length) % filtered.length : 0,
        );
      } else if (e.key === 'Enter' && filtered[activeIndex]) {
        e.preventDefault();
        filtered[activeIndex].action();
        onClose();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, filtered, activeIndex, onClose]);

  return (
    <AnimatePresence>
      {open && (
        <motion.div
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          exit={{ opacity: 0 }}
          transition={{ duration: 0.14 }}
          className="fixed inset-0 z-50 flex items-start justify-center bg-black/35 px-4 pt-[14vh] backdrop-blur-[2px]"
          onClick={onClose}
          role="dialog"
          aria-modal="true"
          aria-label="Command palette"
        >
          <motion.div
            initial={{ opacity: 0, y: -10, scale: 0.98 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={{ opacity: 0, y: -6, scale: 0.98 }}
            transition={{ duration: 0.16 }}
            onClick={(e) => e.stopPropagation()}
            className="w-full max-w-lg overflow-hidden rounded-xl border border-[var(--ef-border-strong)] bg-[var(--ef-surface-elevated)] shadow-[var(--ef-shadow-md)]"
          >
            <div className="flex items-center gap-3 border-b border-[var(--ef-border)] px-4 py-3">
              <Search className="h-4 w-4 text-[var(--ef-muted)]" />
              <input
                autoFocus
                type="text"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder="Jump to screen, submit a job, or toggle theme..."
                className="w-full bg-transparent text-sm text-[var(--ef-ink)] placeholder:text-[var(--ef-muted)] focus:outline-none"
              />
              <kbd className="rounded border border-[var(--ef-border)] px-1.5 py-0.5 font-mono text-[10px] text-[var(--ef-muted)]">
                ESC
              </kbd>
            </div>
            <div className="max-h-80 overflow-y-auto py-2">
              {filtered.length === 0 ? (
                <div className="px-4 py-8 text-center text-sm text-[var(--ef-muted)]">
                  No matching commands.
                </div>
              ) : (
                filtered.map((item, idx) => (
                  <button
                    key={item.id}
                    type="button"
                    onMouseEnter={() => setActiveIndex(idx)}
                    onClick={() => {
                      item.action();
                      onClose();
                    }}
                    className={`flex w-full items-center justify-between px-4 py-2.5 text-left text-sm transition-colors ${
                      idx === activeIndex
                        ? 'bg-[var(--ef-surface)] text-[var(--ef-ink)]'
                        : 'text-[var(--ef-ink-secondary)]'
                    }`}
                  >
                    <span className="flex items-center gap-3">
                      <span className="text-[var(--ef-muted)]">{item.icon}</span>
                      <span>{item.label}</span>
                    </span>
                    <span className="font-mono text-[11px] text-[var(--ef-muted)]">
                      {item.hint || item.section}
                    </span>
                  </button>
                ))
              )}
            </div>
          </motion.div>
        </motion.div>
      )}
    </AnimatePresence>
  );
}
