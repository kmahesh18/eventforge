import { useEffect, useState } from 'react';
import { Link, NavLink, Outlet, useLocation, useNavigate } from 'react-router-dom';
import { Command, LogOut, Menu, Moon, Sun, User, X } from 'lucide-react';
import { LogoWordmark } from './Logo';
import { CommandPalette } from './CommandPalette';
import { useEventStream } from '../lib/useEventStream';
import { runDemoJob } from '../lib/api';
import { useAuth } from '../lib/auth';

// Consolidated 6-activity top navigation (clean, uncluttered, editorial)
const NAV_ITEMS = [
  { to: '/workspace', label: 'Workspace' },
  { to: '/jobs', label: 'Jobs' },
  { to: '/workflows', label: 'Workflows' },
  { to: '/schedules', label: 'Schedules' },
  { to: '/developers', label: 'Developers' },
  { to: '/settings', label: 'Settings' },
];

const CONTEXT_SUBNAV: Array<{ match: string[]; items: Array<{ to: string; label: string }> }> = [
  {
    match: ['/workspace', '/playground', '/batches', '/datasets', '/perf-lab'],
    items: [
      { to: '/workspace', label: 'Overview' },
      { to: '/playground', label: 'Playground' },
      { to: '/batches', label: 'Batches' },
      { to: '/datasets', label: 'Datasets' },
      { to: '/perf-lab', label: 'Perf Lab' },
    ],
  },
  {
    match: ['/jobs', '/dead-letters', '/workers'],
    items: [
      { to: '/jobs', label: 'History' },
      { to: '/dead-letters', label: 'Dead Letters' },
      { to: '/workers', label: 'Workers' },
    ],
  },
  {
    match: ['/developers', '/infrastructure', '/learn', '/docs'],
    items: [
      { to: '/developers', label: 'Quickstart, Keys & Webhooks' },
      { to: '/infrastructure', label: 'Infrastructure & Observability' },
      { to: '/learn', label: 'Learning Centre' },
      { to: '/docs', label: 'API Reference' },
    ],
  },
];

export function Layout() {
  const navigate = useNavigate();
  const location = useLocation();
  const { connected } = useEventStream();
  const { authenticated, user, projects, activeProject, setActiveProjectId, logout } = useAuth();
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false);
  const [theme, setTheme] = useState<'light' | 'dark'>(() => {
    const saved = window.localStorage.getItem('eventforge-theme');
    return saved === 'dark' ? 'dark' : 'light';
  });

  useEffect(() => {
    document.documentElement.setAttribute('data-theme', theme);
    window.localStorage.setItem('eventforge-theme', theme);
  }, [theme]);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setPaletteOpen((prev) => !prev);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  const handleToggleTheme = () => setTheme((t) => (t === 'light' ? 'dark' : 'light'));

  const handleRunDemoFromPalette = async () => {
    try {
      const job = await runDemoJob();
      navigate(`/jobs/${job.id}`);
    } catch {
      navigate('/playground');
    }
  };

  const activeSubnav = CONTEXT_SUBNAV.find((g) =>
    g.match.some((prefix) => location.pathname === prefix || location.pathname.startsWith(prefix + '/')),
  );

  return (
    <div className="min-h-screen bg-[var(--ef-bg)] text-[var(--ef-ink)] transition-colors duration-200">
      <header className="sticky top-0 z-30 border-b border-[var(--ef-border)] bg-[var(--ef-bg)]/90 backdrop-blur-md">
        <div className="mx-auto flex h-16 max-w-6xl items-center justify-between gap-3 px-4 sm:px-6 lg:px-8">
          <div className="flex items-center gap-4 lg:gap-6">
            <Link to="/" className="shrink-0 focus-visible:outline-none">
              <LogoWordmark size={26} />
            </Link>

            <nav aria-label="Primary" className="hidden items-center gap-0.5 lg:flex">
              {NAV_ITEMS.map((item) => (
                <NavLink
                  key={item.to}
                  to={item.to}
                  className={({ isActive }) =>
                    `whitespace-nowrap rounded-full px-3 py-1.5 text-sm transition-colors ${
                      isActive
                        ? 'bg-[var(--ef-surface)] font-medium text-[var(--ef-ink)]'
                        : 'text-[var(--ef-muted)] hover:text-[var(--ef-ink)]'
                    }`
                  }
                >
                  {item.label}
                </NavLink>
              ))}
            </nav>
          </div>

          <div className="flex shrink-0 items-center gap-2">
            {/* Project Switcher when authenticated */}
            {authenticated && projects.length > 0 && (
              <select
                aria-label="Active project"
                value={activeProject?.id ?? ''}
                onChange={(e) => setActiveProjectId(e.target.value)}
                className="hidden max-w-[150px] truncate rounded-full border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] px-2.5 py-1 font-mono text-[11px] text-[var(--ef-ink)] md:inline-block"
              >
                {projects.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name}
                  </option>
                ))}
              </select>
            )}

            <span
              className="hidden items-center gap-1.5 font-mono text-[11px] text-[var(--ef-muted)] xl:inline-flex"
              title={connected ? 'Live Server-Sent Events connected' : 'Reconnecting SSE stream'}
            >
              <span
                className="h-1.5 w-1.5 rounded-full"
                style={{
                  backgroundColor: connected ? 'var(--ef-sage)' : 'var(--ef-amber)',
                }}
              />
              {connected ? 'live' : 'syncing'}
            </span>

            <button
              type="button"
              onClick={() => setPaletteOpen(true)}
              className="hidden items-center gap-1.5 rounded-full border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] px-2.5 py-1.5 text-xs text-[var(--ef-muted)] transition-colors hover:border-[var(--ef-border-strong)] hover:text-[var(--ef-ink)] sm:inline-flex"
              aria-label="Open command palette"
            >
              <Command className="h-3.5 w-3.5" />
              <kbd className="hidden font-mono text-[10px] xl:inline">Ctrl K</kbd>
            </button>

            {authenticated && user ? (
              <button
                type="button"
                onClick={() => void logout()}
                title={`Sign out (${user.email})`}
                className="hidden items-center gap-1.5 rounded-full border border-[var(--ef-border)] px-2.5 py-1.5 font-mono text-[11px] text-[var(--ef-muted)] hover:text-[var(--ef-ink)] sm:inline-flex"
              >
                <LogOut className="h-3.5 w-3.5" />
                <span className="max-w-[80px] truncate">{user.display_name}</span>
              </button>
            ) : (
              <Link
                to="/login"
                className="hidden items-center gap-1.5 rounded-full bg-[var(--ef-ink)] px-3 py-1.5 text-xs font-medium text-[var(--ef-bg)] sm:inline-flex"
              >
                <User className="h-3.5 w-3.5" />
                Sign in
              </Link>
            )}

            <button
              type="button"
              onClick={handleToggleTheme}
              className="inline-flex h-8 w-8 items-center justify-center rounded-full border border-[var(--ef-border)] text-[var(--ef-muted)] transition-colors hover:border-[var(--ef-border-strong)] hover:text-[var(--ef-ink)]"
              aria-label={theme === 'light' ? 'Switch to dark mode' : 'Switch to light mode'}
            >
              {theme === 'light' ? <Moon className="h-4 w-4" /> : <Sun className="h-4 w-4" />}
            </button>

            <button
              type="button"
              onClick={() => setMobileMenuOpen((o) => !o)}
              className="inline-flex h-8 w-8 items-center justify-center rounded-full border border-[var(--ef-border)] text-[var(--ef-muted)] lg:hidden"
              aria-label="Toggle navigation menu"
            >
              {mobileMenuOpen ? <X className="h-4 w-4" /> : <Menu className="h-4 w-4" />}
            </button>
          </div>
        </div>

        {/* Contextual sub-navigation bar */}
        {activeSubnav && (
          <div className="border-t border-[var(--ef-border)] bg-[var(--ef-surface-elevated)]/60">
            <div className="mx-auto flex max-w-6xl items-center gap-2 overflow-x-auto px-4 py-2 sm:px-6 lg:px-8">
              {activeSubnav.items.map((sub) => (
                <NavLink
                  key={sub.to}
                  to={sub.to}
                  className={({ isActive }) =>
                    `whitespace-nowrap rounded-full px-2.5 py-1 font-mono text-[11px] transition-colors ${
                      isActive
                        ? 'bg-[var(--ef-ink)] text-[var(--ef-bg)]'
                        : 'text-[var(--ef-muted)] hover:text-[var(--ef-ink)]'
                    }`
                  }
                >
                  {sub.label}
                </NavLink>
              ))}
            </div>
          </div>
        )}

        {mobileMenuOpen && (
          <nav
            aria-label="Mobile"
            className="border-t border-[var(--ef-border)] bg-[var(--ef-bg)] px-4 py-3 lg:hidden"
          >
            <div className="flex flex-col gap-1">
              {NAV_ITEMS.map((item) => (
                <NavLink
                  key={item.to}
                  to={item.to}
                  onClick={() => setMobileMenuOpen(false)}
                  className={({ isActive }) =>
                    `rounded-lg px-3 py-2 text-sm ${
                      isActive
                        ? 'bg-[var(--ef-surface)] font-medium text-[var(--ef-ink)]'
                        : 'text-[var(--ef-muted)]'
                    }`
                  }
                >
                  {item.label}
                </NavLink>
              ))}
              {!authenticated && (
                <Link
                  to="/login"
                  onClick={() => setMobileMenuOpen(false)}
                  className="mt-2 rounded-lg bg-[var(--ef-ink)] px-3 py-2 text-center text-sm font-medium text-[var(--ef-bg)]"
                >
                  Sign in / Register
                </Link>
              )}
            </div>
          </nav>
        )}
      </header>

      <main className="mx-auto max-w-6xl px-4 pb-24 pt-8 sm:px-6 lg:px-8">
        <Outlet />
      </main>

      <footer className="border-t border-[var(--ef-border)] py-8">
        <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-4 px-4 text-xs text-[var(--ef-muted)] sm:px-6 lg:px-8">
          <span className="font-mono">EventForge · Phase 4 · Polyglot Developer Platform</span>
          <div className="flex items-center gap-5">
            <Link to="/workflows" className="hover:text-[var(--ef-ink)]">
              Workflows
            </Link>
            <Link to="/schedules" className="hover:text-[var(--ef-ink)]">
              Schedules
            </Link>
            <Link to="/developers" className="hover:text-[var(--ef-ink)]">
              CLI &amp; SDKs
            </Link>
            <Link to="/docs" className="hover:text-[var(--ef-ink)]">
              API Reference
            </Link>
          </div>
        </div>
      </footer>

      <CommandPalette
        open={paletteOpen}
        onClose={() => setPaletteOpen(false)}
        theme={theme}
        onToggleTheme={handleToggleTheme}
        onRunDemo={handleRunDemoFromPalette}
      />
    </div>
  );
}
