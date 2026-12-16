import { useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { ArrowRight, Lock } from 'lucide-react';
import { useAuth } from '../lib/auth';
import { loginUser, registerUser } from '../lib/platformApi';

export function AuthPage({ mode }: { mode: 'login' | 'register' }) {
  const navigate = useNavigate();
  const { refresh } = useAuth();
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [displayName, setDisplayName] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      if (mode === 'register') {
        await registerUser(email, password, displayName);
      } else {
        await loginUser(email, password);
      }
      await refresh();
      navigate('/workspace');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Authentication failed');
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="mx-auto max-w-md py-12">
      <div className="space-y-2 text-center">
        <span className="inline-flex items-center gap-1.5 font-mono text-xs uppercase tracking-[0.14em] text-[var(--ef-muted)]">
          <Lock className="h-3.5 w-3.5" />
          Local Argon2id · HTTP-Only Session
        </span>
        <h1 className="text-display-lg text-[var(--ef-ink)]">
          {mode === 'register' ? (
            <>
              Create your <span className="italic">workspace.</span>
            </>
          ) : (
            <>
              Welcome <span className="italic">back.</span>
            </>
          )}
        </h1>
        <p className="text-sm text-[var(--ef-ink-secondary)]">
          {mode === 'register'
            ? 'Automatically provisions an isolated organization, default project, and CSRF-protected session.'
            : 'Sign in to access your projects, workflows, schedules, and API keys.'}
        </p>
      </div>

      <form
        onSubmit={(e) => void handleSubmit(e)}
        className="mt-8 space-y-5 rounded-2xl border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] p-7"
      >
        {mode === 'register' && (
          <label className="block space-y-1.5">
            <span className="font-mono text-xs uppercase text-[var(--ef-muted)]">Display Name</span>
            <input
              type="text"
              required
              value={displayName}
              onChange={(e) => setDisplayName(e.target.value)}
              placeholder="Mahesh Kolli"
              className="w-full rounded-lg border border-[var(--ef-border)] bg-[var(--ef-bg)] px-3.5 py-2.5 text-sm text-[var(--ef-ink)]"
            />
          </label>
        )}

        <label className="block space-y-1.5">
          <span className="font-mono text-xs uppercase text-[var(--ef-muted)]">Email</span>
          <input
            type="email"
            required
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            placeholder="dev@eventforge.local"
            className="w-full rounded-lg border border-[var(--ef-border)] bg-[var(--ef-bg)] px-3.5 py-2.5 text-sm text-[var(--ef-ink)]"
          />
        </label>

        <label className="block space-y-1.5">
          <span className="font-mono text-xs uppercase text-[var(--ef-muted)]">
            Password {mode === 'register' && '(min 8 chars)'}
          </span>
          <input
            type="password"
            required
            minLength={8}
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            placeholder="••••••••••••"
            className="w-full rounded-lg border border-[var(--ef-border)] bg-[var(--ef-bg)] px-3.5 py-2.5 text-sm text-[var(--ef-ink)]"
          />
        </label>

        {error && <p className="font-mono text-xs text-red-600 dark:text-red-400">{error}</p>}

        <button
          type="submit"
          disabled={busy}
          className="inline-flex w-full items-center justify-center gap-2 rounded-full bg-[var(--ef-ink)] px-5 py-2.5 text-sm font-medium text-[var(--ef-bg)] transition-opacity hover:opacity-90 disabled:opacity-40"
        >
          {busy ? 'Authenticating...' : mode === 'register' ? 'Create Account' : 'Sign In'}
          <ArrowRight className="h-4 w-4" />
        </button>
      </form>

      <p className="mt-6 text-center text-xs text-[var(--ef-muted)]">
        {mode === 'register' ? (
          <>
            Already have an account?{' '}
            <Link to="/login" className="text-[var(--ef-accent)] underline underline-offset-4">
              Sign in
            </Link>
          </>
        ) : (
          <>
            New to EventForge?{' '}
            <Link to="/register" className="text-[var(--ef-accent)] underline underline-offset-4">
              Create a free local workspace
            </Link>
          </>
        )}
      </p>
    </div>
  );
}
