import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from 'react-router-dom';
import { Building2, LogOut, Plus, ShieldCheck, Users } from 'lucide-react';
import { useAuth } from '../lib/auth';
import {
  addOrgMember,
  changePassword,
  createOrganization,
  createProject,
  listAuditLogs,
  listOrgMembers,
  listSessions,
  logoutAllSessions,
  revokeSession,
} from '../lib/platformApi';

export function SettingsPage() {
  const { authenticated, user, organizations, projects, activeProject, setActiveProjectId, refresh } =
    useAuth();
  const queryClient = useQueryClient();

  const [newOrgName, setNewOrgName] = useState('');
  const [newProjName, setNewProjName] = useState('');
  const [inviteEmail, setInviteEmail] = useState('');
  const [inviteRole, setInviteRole] = useState<'admin' | 'developer' | 'viewer'>('developer');
  const [curPw, setCurPw] = useState('');
  const [newPw, setNewPw] = useState('');
  const [notice, setNotice] = useState<string | null>(null);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);

  const activeOrgId = activeProject?.organization_id ?? organizations[0]?.id;

  const sessionsQuery = useQuery({
    queryKey: ['sessions'],
    queryFn: listSessions,
    enabled: authenticated,
  });

  const membersQuery = useQuery({
    queryKey: ['org-members', activeOrgId],
    queryFn: () => listOrgMembers(activeOrgId!),
    enabled: authenticated && Boolean(activeOrgId),
  });

  const auditQuery = useQuery({
    queryKey: ['audit-logs', activeProject?.id],
    queryFn: () => listAuditLogs(activeProject!.id),
    enabled: authenticated && Boolean(activeProject?.id),
  });

  if (!authenticated || !user) {
    return (
      <div className="py-16 text-center space-y-4">
        <h1 className="text-display-lg text-[var(--ef-ink)]">
          Workspace <span className="italic">settings.</span>
        </h1>
        <p className="text-sm text-[var(--ef-muted)]">
          Sign in to manage organizations, projects, RBAC members, sessions, and audit logs.
        </p>
        <Link
          to="/login"
          className="inline-flex rounded-full bg-[var(--ef-ink)] px-5 py-2.5 text-sm font-medium text-[var(--ef-bg)]"
        >
          Sign In
        </Link>
      </div>
    );
  }

  return (
    <div className="space-y-12">
      <header className="border-b border-[var(--ef-border)] pb-8">
        <span className="font-mono text-xs uppercase tracking-[0.14em] text-[var(--ef-muted)]">
          Multi-Tenant Governance · RBAC · Audit Ledger
        </span>
        <h1 className="text-display-lg mt-1 text-[var(--ef-ink)]">
          Workspace <span className="italic">settings.</span>
        </h1>
        <p className="mt-2 font-mono text-xs text-[var(--ef-muted)]">
          Signed in as {user.display_name} ({user.email}) · Active project: {activeProject?.name ?? '—'} (
          {activeProject?.role ?? 'member'})
        </p>
      </header>

      {notice && <p className="font-mono text-xs text-[var(--ef-sage)]">{notice}</p>}
      {errorMsg && <p className="font-mono text-xs text-red-600">{errorMsg}</p>}

      <div className="grid grid-cols-1 gap-10 lg:grid-cols-2">
        {/* Organizations & Projects */}
        <section className="space-y-5">
          <div className="flex items-center gap-2">
            <Building2 className="h-4 w-4 text-[var(--ef-accent)]" />
            <h2 className="font-editorial text-2xl text-[var(--ef-ink)]">Organizations &amp; Projects</h2>
          </div>

          <form
            onSubmit={async (e) => {
              e.preventDefault();
              setErrorMsg(null);
              try {
                await createOrganization(newOrgName);
                setNewOrgName('');
                setNotice('Organization created.');
                await refresh();
              } catch (err) {
                setErrorMsg(err instanceof Error ? err.message : 'Failed');
              }
            }}
            className="flex gap-2"
          >
            <input
              type="text"
              required
              value={newOrgName}
              onChange={(e) => setNewOrgName(e.target.value)}
              placeholder="New organization name..."
              className="flex-1 rounded-lg border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] px-3 py-2 text-sm text-[var(--ef-ink)]"
            />
            <button
              type="submit"
              className="inline-flex items-center gap-1 rounded-full bg-[var(--ef-ink)] px-4 py-2 text-xs font-medium text-[var(--ef-bg)]"
            >
              <Plus className="h-3.5 w-3.5" />
              Org
            </button>
          </form>

          {activeOrgId && (
            <form
              onSubmit={async (e) => {
                e.preventDefault();
                setErrorMsg(null);
                try {
                  await createProject(activeOrgId, newProjName, '');
                  setNewProjName('');
                  setNotice('Project created.');
                  await refresh();
                } catch (err) {
                  setErrorMsg(err instanceof Error ? err.message : 'Failed');
                }
              }}
              className="flex gap-2"
            >
              <input
                type="text"
                required
                value={newProjName}
                onChange={(e) => setNewProjName(e.target.value)}
                placeholder="New project name in active org..."
                className="flex-1 rounded-lg border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] px-3 py-2 text-sm text-[var(--ef-ink)]"
              />
              <button
                type="submit"
                className="inline-flex items-center gap-1 rounded-full border border-[var(--ef-border)] px-4 py-2 text-xs font-medium text-[var(--ef-ink)]"
              >
                <Plus className="h-3.5 w-3.5" />
                Project
              </button>
            </form>
          )}

          <div className="divide-y divide-[var(--ef-border)] border-y border-[var(--ef-border)]">
            {projects.map((p) => (
              <div key={p.id} className="flex items-center justify-between py-3 text-xs">
                <div>
                  <p className="font-medium text-[var(--ef-ink)]">{p.name}</p>
                  <p className="font-mono text-[11px] text-[var(--ef-muted)]">
                    role: {p.role} · {p.id.slice(0, 8)}
                  </p>
                </div>
                <button
                  type="button"
                  onClick={() => setActiveProjectId(p.id)}
                  className={`rounded-full px-3 py-1 font-mono text-[11px] ${
                    activeProject?.id === p.id
                      ? 'bg-[var(--ef-sage)] text-white'
                      : 'border border-[var(--ef-border)] text-[var(--ef-muted)]'
                  }`}
                >
                  {activeProject?.id === p.id ? 'Active' : 'Switch'}
                </button>
              </div>
            ))}
          </div>
        </section>

        {/* RBAC Members */}
        <section className="space-y-5">
          <div className="flex items-center gap-2">
            <Users className="h-4 w-4 text-[var(--ef-sage)]" />
            <h2 className="font-editorial text-2xl text-[var(--ef-ink)]">Organization members (RBAC)</h2>
          </div>

          {activeOrgId && (
            <form
              onSubmit={async (e) => {
                e.preventDefault();
                setErrorMsg(null);
                try {
                  await addOrgMember(activeOrgId, inviteEmail, inviteRole);
                  setInviteEmail('');
                  setNotice('Member added/invited.');
                  void queryClient.invalidateQueries({ queryKey: ['org-members', activeOrgId] });
                } catch (err) {
                  setErrorMsg(err instanceof Error ? err.message : 'Invite failed');
                }
              }}
              className="flex flex-wrap gap-2"
            >
              <input
                type="email"
                required
                value={inviteEmail}
                onChange={(e) => setInviteEmail(e.target.value)}
                placeholder="teammate@company.local"
                className="flex-1 rounded-lg border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] px-3 py-2 text-sm text-[var(--ef-ink)]"
              />
              <select
                value={inviteRole}
                onChange={(e) => setInviteRole(e.target.value as 'admin' | 'developer' | 'viewer')}
                className="rounded-lg border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] px-2.5 py-2 font-mono text-xs text-[var(--ef-ink)]"
              >
                <option value="admin">admin</option>
                <option value="developer">developer</option>
                <option value="viewer">viewer</option>
              </select>
              <button
                type="submit"
                className="rounded-full bg-[var(--ef-ink)] px-4 py-2 text-xs font-medium text-[var(--ef-bg)]"
              >
                Invite
              </button>
            </form>
          )}

          <div className="divide-y divide-[var(--ef-border)] border-y border-[var(--ef-border)]">
            {(membersQuery.data?.items ?? []).map((m) => (
              <div key={m.user_id} className="flex items-center justify-between py-2.5 text-xs">
                <div>
                  <p className="font-medium text-[var(--ef-ink)]">{m.display_name}</p>
                  <p className="font-mono text-[11px] text-[var(--ef-muted)]">{m.email}</p>
                </div>
                <span className="rounded-full border border-[var(--ef-border)] px-2.5 py-0.5 font-mono text-[10px] uppercase text-[var(--ef-ink)]">
                  {m.role}
                </span>
              </div>
            ))}
          </div>
        </section>

        {/* Active Sessions & Password */}
        <section className="space-y-5">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-2">
              <ShieldCheck className="h-4 w-4 text-[var(--ef-accent)]" />
              <h2 className="font-editorial text-2xl text-[var(--ef-ink)]">Active sessions</h2>
            </div>
            <button
              type="button"
              onClick={async () => {
                await logoutAllSessions();
                await refresh();
              }}
              className="inline-flex items-center gap-1 font-mono text-xs text-red-500 hover:underline"
            >
              <LogOut className="h-3.5 w-3.5" />
              Logout all
            </button>
          </div>

          <div className="divide-y divide-[var(--ef-border)] border-y border-[var(--ef-border)] font-mono text-xs">
            {(sessionsQuery.data?.items ?? []).map((s) => (
              <div key={s.id} className="flex items-center justify-between py-2.5">
                <div>
                  <p className="text-[var(--ef-ink)]">
                    {s.ip_address || '127.0.0.1'} {s.current && '(current)'}
                  </p>
                  <p className="text-[11px] text-[var(--ef-muted)]">
                    last seen {new Date(s.last_seen_at).toLocaleString()}
                  </p>
                </div>
                {!s.current && (
                  <button
                    type="button"
                    onClick={async () => {
                      await revokeSession(s.id);
                      void queryClient.invalidateQueries({ queryKey: ['sessions'] });
                    }}
                    className="text-red-500 hover:underline"
                  >
                    Revoke
                  </button>
                )}
              </div>
            ))}
          </div>

          <form
            onSubmit={async (e) => {
              e.preventDefault();
              setErrorMsg(null);
              try {
                await changePassword(curPw, newPw);
                setCurPw('');
                setNewPw('');
                setNotice('Password updated.');
              } catch (err) {
                setErrorMsg(err instanceof Error ? err.message : 'Password change failed');
              }
            }}
            className="grid grid-cols-1 gap-2 sm:grid-cols-3"
          >
            <input
              type="password"
              required
              value={curPw}
              onChange={(e) => setCurPw(e.target.value)}
              placeholder="Current password"
              className="rounded-lg border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] px-3 py-2 text-xs text-[var(--ef-ink)]"
            />
            <input
              type="password"
              required
              minLength={8}
              value={newPw}
              onChange={(e) => setNewPw(e.target.value)}
              placeholder="New password (8+)"
              className="rounded-lg border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] px-3 py-2 text-xs text-[var(--ef-ink)]"
            />
            <button
              type="submit"
              className="rounded-full border border-[var(--ef-border)] px-3 py-2 text-xs font-medium text-[var(--ef-ink)] hover:border-[var(--ef-ink)]"
            >
              Update Password
            </button>
          </form>
        </section>

        {/* Audit Logs */}
        <section className="space-y-4">
          <h2 className="font-editorial text-2xl text-[var(--ef-ink)]">Project audit log</h2>
          <div className="divide-y divide-[var(--ef-border)] border-y border-[var(--ef-border)] font-mono text-xs">
            {(auditQuery.data?.items ?? []).length === 0 ? (
              <p className="py-4 text-[var(--ef-muted)]">No audit events recorded for this project yet.</p>
            ) : (
              (auditQuery.data?.items ?? []).slice(0, 12).map((a) => (
                <div key={a.id} className="flex items-center justify-between py-2.5">
                  <span className="text-[var(--ef-ink)]">{a.action}</span>
                  <span className="text-[var(--ef-muted)]">{a.resource_type}</span>
                  <span className="text-[11px] text-[var(--ef-muted)]">
                    {new Date(a.created_at).toLocaleTimeString()}
                  </span>
                </div>
              ))
            )}
          </div>
        </section>
      </div>
    </div>
  );
}
