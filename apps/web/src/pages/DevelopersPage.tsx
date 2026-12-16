import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from 'react-router-dom';
import { Check, Copy, KeyRound, Plus, RefreshCw, Trash2, Webhook } from 'lucide-react';
import { useAuth } from '../lib/auth';
import {
  createAPIKey,
  createWebhook,
  deleteWebhook,
  listAPIKeys,
  listWebhooks,
  revokeAPIKey,
  rotateWebhookSecret,
} from '../lib/platformApi';

export function DevelopersPage() {
  const { authenticated, activeProject } = useAuth();
  const queryClient = useQueryClient();
  const [sdkTab, setSdkTab] = useState<'python' | 'typescript' | 'cli' | 'curl'>('python');
  const [copied, setCopied] = useState(false);

  // API key form
  const [keyName, setKeyName] = useState('Local CLI & SDK');
  const [newKeySecret, setNewKeySecret] = useState<string | null>(null);
  const [keyErr, setKeyErr] = useState<string | null>(null);

  // Webhook form
  const [whName, setWhName] = useState('Completion Receiver');
  const [whUrl, setWhUrl] = useState('');
  const [whSecret, setWhSecret] = useState<string | null>(null);
  const [whErr, setWhErr] = useState<string | null>(null);

  const keysQuery = useQuery({
    queryKey: ['api-keys', activeProject?.id],
    queryFn: () => listAPIKeys(activeProject!.id),
    enabled: authenticated && Boolean(activeProject?.id),
  });

  const webhooksQuery = useQuery({
    queryKey: ['webhooks', activeProject?.id],
    queryFn: listWebhooks,
    enabled: authenticated && Boolean(activeProject?.id),
  });

  const snippetKey = newKeySecret ?? 'ef_live_YOUR_API_KEY';

  const SNIPPETS: Record<typeof sdkTab, string> = {
    python: `pip install -e sdks/python

from eventforge import EventForge

client = EventForge(api_key="${snippetKey}", base_url="http://127.0.0.1:8080")
artifact = client.artifacts.upload("testdata/sample-editorial.png")
job = client.jobs.submit("image.resize", artifact_id=artifact.id, width=640, runtime="rust")
result = job.wait()
result.download("output.png")`,
    typescript: `cd sdks/typescript && pnpm install && pnpm build

import { EventForgeClient } from '@eventforge/sdk';

const client = new EventForgeClient({
  apiKey: process.env.EVENTFORGE_API_KEY,
  baseUrl: 'http://127.0.0.1:8080',
});
const art = await client.uploadArtifact('testdata/sample-editorial.png');
const job = await client.submitJob({
  type: 'image.resize',
  inputArtifactId: art.id,
  runtime: 'rust',
  payload: { width: 640, preserve_aspect_ratio: true },
});
const done = await client.waitForJob(job.id);`,
    cli: `cd cli && go build -o bin/eventforge ./cmd/eventforge
./cli/bin/eventforge login --api-key "${snippetKey}"
./cli/bin/eventforge run image.resize --file testdata/sample-editorial.png --width 640 --runtime rust -o resized.png`,
    curl: `ART_ID=$(curl -sf -X POST http://127.0.0.1:8080/api/v1/artifacts \\
  -H "Authorization: Bearer ${snippetKey}" \\
  -F "file=@testdata/sample-editorial.png" | jq -r '.id')

curl -sf -X POST http://127.0.0.1:8080/api/v1/jobs \\
  -H "Authorization: Bearer ${snippetKey}" \\
  -H "Content-Type: application/json" \\
  -d "{\\"type\\":\\"image.resize\\",\\"input_artifact_id\\":\\"$ART_ID\\",\\"requested_runtime\\":\\"rust\\",\\"payload\\":{\\"width\\":640}}"`,
  };

  const handleCopySnippet = async () => {
    await navigator.clipboard.writeText(SNIPPETS[sdkTab]);
    setCopied(true);
    setTimeout(() => setCopied(false), 1800);
  };

  const handleCreateKey = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeProject) return;
    setKeyErr(null);
    try {
      const res = await createAPIKey(activeProject.id, keyName, [
        'jobs:read',
        'jobs:write',
        'jobs:cancel',
        'artifacts:read',
        'artifacts:write',
        'workflows:read',
        'workflows:write',
        'workflows:run',
        'schedules:read',
        'schedules:write',
      ]);
      setNewKeySecret(res.secret);
      void queryClient.invalidateQueries({ queryKey: ['api-keys', activeProject.id] });
    } catch (err) {
      setKeyErr(err instanceof Error ? err.message : 'Failed to create API key');
    }
  };

  const handleCreateWebhook = async (e: React.FormEvent) => {
    e.preventDefault();
    setWhErr(null);
    try {
      const res = await createWebhook(whName, whUrl, [
        'job.succeeded',
        'job.failed',
        'workflow.succeeded',
        'schedule.triggered',
      ]);
      setWhSecret(res.signing_secret);
      setWhUrl('');
      void queryClient.invalidateQueries({ queryKey: ['webhooks'] });
    } catch (err) {
      setWhErr(err instanceof Error ? err.message : 'Failed to create webhook');
    }
  };

  return (
    <div className="space-y-12">
      <header className="border-b border-[var(--ef-border)] pb-8">
        <span className="font-mono text-xs uppercase tracking-[0.14em] text-[var(--ef-muted)]">
          CLI · Python SDK · TypeScript SDK · Webhooks
        </span>
        <h1 className="text-display-lg mt-1 text-[var(--ef-ink)]">
          Developer <span className="italic">platform.</span>
        </h1>
        <p className="mt-2 max-w-2xl text-sm text-[var(--ef-ink-secondary)]">
          Generate project-scoped API keys, integrate via Python, TypeScript, Go CLI, or curl, and
          subscribe to HMAC-SHA256 signed webhooks.
        </p>
      </header>

      {/* Quickstart Snippets */}
      <section className="space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2">
            {(['python', 'typescript', 'cli', 'curl'] as const).map((t) => (
              <button
                key={t}
                type="button"
                onClick={() => setSdkTab(t)}
                className={`rounded-full px-3.5 py-1.5 font-mono text-xs uppercase ${
                  sdkTab === t
                    ? 'bg-[var(--ef-ink)] text-[var(--ef-bg)]'
                    : 'border border-[var(--ef-border)] text-[var(--ef-muted)] hover:text-[var(--ef-ink)]'
                }`}
              >
                {t}
              </button>
            ))}
          </div>
          <button
            type="button"
            onClick={() => void handleCopySnippet()}
            className="inline-flex items-center gap-1.5 rounded-full border border-[var(--ef-border)] px-3 py-1.5 font-mono text-xs text-[var(--ef-muted)] hover:text-[var(--ef-ink)]"
          >
            {copied ? <Check className="h-3.5 w-3.5 text-[var(--ef-sage)]" /> : <Copy className="h-3.5 w-3.5" />}
            {copied ? 'Copied' : 'Copy snippet'}
          </button>
        </div>
        <pre className="overflow-x-auto rounded-2xl border border-[var(--ef-border)] bg-[var(--ef-surface)] p-5 font-mono text-xs leading-relaxed text-[var(--ef-ink)]">
          {SNIPPETS[sdkTab]}
        </pre>
      </section>

      {!authenticated ? (
        <div className="rounded-2xl border border-dashed border-[var(--ef-border-strong)] p-8 text-center">
          <p className="font-editorial text-2xl text-[var(--ef-ink)]">Sign in to manage API keys &amp; webhooks.</p>
          <Link
            to="/register"
            className="mt-4 inline-flex rounded-full bg-[var(--ef-ink)] px-5 py-2 text-xs font-medium text-[var(--ef-bg)]"
          >
            Create Workspace
          </Link>
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-10 lg:grid-cols-2">
          {/* Scoped API Keys */}
          <section className="space-y-5">
            <div className="flex items-center gap-2">
              <KeyRound className="h-4 w-4 text-[var(--ef-accent)]" />
              <h2 className="font-editorial text-2xl text-[var(--ef-ink)]">Project API keys</h2>
            </div>

            <form onSubmit={(e) => void handleCreateKey(e)} className="flex gap-2">
              <input
                type="text"
                required
                value={keyName}
                onChange={(e) => setKeyName(e.target.value)}
                placeholder="Key name (e.g. CI Pipeline)"
                className="flex-1 rounded-lg border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] px-3 py-2 text-sm text-[var(--ef-ink)]"
              />
              <button
                type="submit"
                className="inline-flex items-center gap-1.5 rounded-full bg-[var(--ef-ink)] px-4 py-2 text-xs font-medium text-[var(--ef-bg)]"
              >
                <Plus className="h-3.5 w-3.5" />
                Generate
              </button>
            </form>

            {newKeySecret && (
              <div className="rounded-xl border border-[var(--ef-accent)] bg-[var(--ef-accent)]/10 p-4 font-mono text-xs">
                <p className="font-medium text-[var(--ef-accent)]">
                  Copy this secret now — it will never be shown again:
                </p>
                <p className="mt-1.5 break-all text-[var(--ef-ink)]">{newKeySecret}</p>
              </div>
            )}
            {keyErr && <p className="font-mono text-xs text-red-600">{keyErr}</p>}

            <div className="divide-y divide-[var(--ef-border)] border-y border-[var(--ef-border)]">
              {(keysQuery.data?.items ?? []).map((k) => (
                <div key={k.id} className="flex items-center justify-between py-3 text-xs">
                  <div>
                    <p className="font-medium text-[var(--ef-ink)]">
                      {k.name}{' '}
                      {k.revoked_at && (
                        <span className="ml-1 font-mono text-[10px] uppercase text-red-500">revoked</span>
                      )}
                    </p>
                    <p className="font-mono text-[11px] text-[var(--ef-muted)]">
                      {k.key_prefix}•••••••• · {k.scopes.length} scopes
                    </p>
                  </div>
                  {!k.revoked_at && activeProject && (
                    <button
                      type="button"
                      onClick={async () => {
                        await revokeAPIKey(activeProject.id, k.id);
                        void queryClient.invalidateQueries({ queryKey: ['api-keys', activeProject.id] });
                      }}
                      className="rounded-full border border-[var(--ef-border)] px-2.5 py-1 font-mono text-[11px] text-[var(--ef-muted)] hover:border-red-500 hover:text-red-500"
                    >
                      Revoke
                    </button>
                  )}
                </div>
              ))}
            </div>
          </section>

          {/* Signed Webhooks */}
          <section className="space-y-5">
            <div className="flex items-center gap-2">
              <Webhook className="h-4 w-4 text-[var(--ef-sage)]" />
              <h2 className="font-editorial text-2xl text-[var(--ef-ink)]">Signed webhooks</h2>
            </div>

            <form onSubmit={(e) => void handleCreateWebhook(e)} className="space-y-2.5">
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                <input
                  type="text"
                  required
                  value={whName}
                  onChange={(e) => setWhName(e.target.value)}
                  placeholder="Webhook label"
                  className="rounded-lg border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] px-3 py-2 text-sm text-[var(--ef-ink)]"
                />
                <input
                  type="url"
                  required
                  value={whUrl}
                  onChange={(e) => setWhUrl(e.target.value)}
                  placeholder="https://hooks.example.com/eventforge"
                  className="rounded-lg border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] px-3 py-2 font-mono text-xs text-[var(--ef-ink)]"
                />
              </div>
              <button
                type="submit"
                className="inline-flex items-center gap-1.5 rounded-full border border-[var(--ef-sage)] px-4 py-1.5 text-xs font-medium text-[var(--ef-sage)] hover:bg-[var(--ef-sage)] hover:text-white"
              >
                <Plus className="h-3.5 w-3.5" />
                Add Endpoint (HMAC-SHA256)
              </button>
            </form>

            {whSecret && (
              <div className="rounded-xl border border-[var(--ef-sage)] bg-[var(--ef-sage)]/10 p-4 font-mono text-xs">
                <p className="font-medium text-[var(--ef-sage)]">Signing secret (X-EventForge-Signature):</p>
                <p className="mt-1 break-all text-[var(--ef-ink)]">{whSecret}</p>
              </div>
            )}
            {whErr && <p className="font-mono text-xs text-red-600">{whErr}</p>}

            <div className="divide-y divide-[var(--ef-border)] border-y border-[var(--ef-border)]">
              {(webhooksQuery.data?.items ?? []).map((w) => (
                <div key={w.id} className="flex items-center justify-between py-3 text-xs">
                  <div className="min-w-0">
                    <p className="font-medium text-[var(--ef-ink)]">{w.name}</p>
                    <p className="truncate font-mono text-[11px] text-[var(--ef-muted)]">{w.url}</p>
                  </div>
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      onClick={async () => {
                        const res = await rotateWebhookSecret(w.id);
                        setWhSecret(res.signing_secret);
                      }}
                      title="Rotate signing secret"
                      className="p-1 text-[var(--ef-muted)] hover:text-[var(--ef-ink)]"
                    >
                      <RefreshCw className="h-3.5 w-3.5" />
                    </button>
                    <button
                      type="button"
                      onClick={async () => {
                        await deleteWebhook(w.id);
                        void queryClient.invalidateQueries({ queryKey: ['webhooks'] });
                      }}
                      className="p-1 text-[var(--ef-muted)] hover:text-red-500"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  </div>
                </div>
              ))}
            </div>
          </section>
        </div>
      )}
    </div>
  );
}
