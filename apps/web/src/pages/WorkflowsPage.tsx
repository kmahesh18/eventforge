import { useCallback, useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from 'react-router-dom';
import {
  addEdge,
  Background,
  Controls,
  MiniMap,
  ReactFlow,
  useEdgesState,
  useNodesState,
  type Connection,
  type Edge,
  type Node,
} from '@xyflow/react';
import '@xyflow/react/dist/style.css';
import { CheckCircle2, Download, Play, Plus, Save, Square, Upload, Wand2 } from 'lucide-react';
import { uploadArtifact } from '../lib/api';
import { useAuth } from '../lib/auth';
import {
  cancelWorkflowRun,
  createWorkflow,
  getWorkflowRun,
  listWorkflowRuns,
  listWorkflows,
  startWorkflowRun,
  updateWorkflow,
  validateWorkflow,
  type WorkflowEdgeDef,
  type WorkflowItem,
  type WorkflowNodeDef,
} from '../lib/platformApi';

const NODE_PALETTE = [
  { type: 'input.artifact', label: 'Input Artifact' },
  { type: 'image.resize', label: 'Image Resize' },
  { type: 'image.compress', label: 'Image Compress' },
  { type: 'image.thumbnail', label: 'Thumbnail (Rust)' },
  { type: 'image.convert', label: 'Image Convert' },
  { type: 'file.checksum', label: 'SHA-256 Checksum' },
  { type: 'file.blake3', label: 'BLAKE3 (Rust)' },
  { type: 'csv.analyze', label: 'CSV Analyze' },
  { type: 'archive.zip', label: 'ZIP Archive' },
  { type: 'control.condition', label: 'Condition Branch' },
  { type: 'control.parallel', label: 'Parallel Split' },
  { type: 'control.join', label: 'Join Barrier' },
  { type: 'control.delay', label: 'Durable Delay' },
  { type: 'notify.complete', label: 'Notify Complete' },
  { type: 'output.artifact', label: 'Output Artifact' },
];

const TEMPLATES: Array<{ name: string; desc: string; nodes: WorkflowNodeDef[]; edges: WorkflowEdgeDef[] }> = [
  {
    name: 'Image Optimization Pipeline',
    desc: 'Upload → Resize (640px) → Compress (q=72) → Output',
    nodes: [
      { key: 'in', type: 'input.artifact', label: 'Input Image', config: {}, position_x: 40, position_y: 120 },
      { key: 'resize', type: 'image.resize', label: 'Resize 640px', config: { width: 640, preserve_aspect_ratio: true, runtime: 'rust' }, position_x: 270, position_y: 120 },
      { key: 'compress', type: 'image.compress', label: 'Compress q=72', config: { quality: 72, runtime: 'rust' }, position_x: 510, position_y: 120 },
      { key: 'out', type: 'output.artifact', label: 'Optimized Output', config: {}, position_x: 750, position_y: 120 },
    ],
    edges: [
      { source: 'in', target: 'resize' },
      { source: 'resize', target: 'compress' },
      { source: 'compress', target: 'out' },
    ],
  },
  {
    name: 'Asset Generation (Fan-Out + ZIP)',
    desc: 'Upload → Parallel Resize & Thumbnail → Join → ZIP Archive',
    nodes: [
      { key: 'in', type: 'input.artifact', label: 'Input Asset', config: {}, position_x: 40, position_y: 140 },
      { key: 'resize', type: 'image.resize', label: 'Web 800px', config: { width: 800, preserve_aspect_ratio: true }, position_x: 280, position_y: 40 },
      { key: 'thumb', type: 'image.thumbnail', label: 'Thumb 128px', config: { size: 128, runtime: 'rust' }, position_x: 280, position_y: 230 },
      { key: 'join', type: 'control.join', label: 'Join Assets', config: {}, position_x: 530, position_y: 140 },
      { key: 'zip', type: 'archive.zip', label: 'Bundle ZIP', config: { archive_name: 'assets.zip' }, position_x: 740, position_y: 140 },
    ],
    edges: [
      { source: 'in', target: 'resize' },
      { source: 'in', target: 'thumb' },
      { source: 'resize', target: 'join' },
      { source: 'thumb', target: 'join' },
      { source: 'join', target: 'zip' },
    ],
  },
  {
    name: 'Data Processing Pipeline (CSV)',
    desc: 'Upload CSV → Analyze Columns → Notify Complete',
    nodes: [
      { key: 'in', type: 'input.artifact', label: 'Input CSV', config: {}, position_x: 60, position_y: 120 },
      { key: 'csv', type: 'csv.analyze', label: 'CSV Profile', config: { has_header: true }, position_x: 320, position_y: 120 },
      { key: 'done', type: 'notify.complete', label: 'Report Ready', config: {}, position_x: 580, position_y: 120 },
    ],
    edges: [
      { source: 'in', target: 'csv' },
      { source: 'csv', target: 'done' },
    ],
  },
  {
    name: 'Dataset Inspection Pipeline',
    desc: 'Inspect Dataset → Validate → Report',
    nodes: [
      { key: 'in', type: 'input.artifact', label: 'Dataset Input', config: {}, position_x: 60, position_y: 120 },
      { key: 'hash', type: 'file.blake3', label: 'BLAKE3 Digest', config: { runtime: 'rust' }, position_x: 310, position_y: 120 },
      { key: 'done', type: 'notify.complete', label: 'Manifest Ready', config: {}, position_x: 570, position_y: 120 },
    ],
    edges: [
      { source: 'in', target: 'hash' },
      { source: 'hash', target: 'done' },
    ],
  },
  {
    name: 'Scheduled Checksum Notification',
    desc: 'Input → SHA-256 Checksum → Completion Notification',
    nodes: [
      { key: 'in', type: 'input.artifact', label: 'Authorized Artifact', config: {}, position_x: 60, position_y: 120 },
      { key: 'chk', type: 'file.checksum', label: 'SHA-256 Verify', config: {}, position_x: 320, position_y: 120 },
      { key: 'done', type: 'notify.complete', label: 'Notify Complete', config: {}, position_x: 580, position_y: 120 },
    ],
    edges: [
      { source: 'in', target: 'chk' },
      { source: 'chk', target: 'done' },
    ],
  },
];

function statusBorderColor(status?: string): string {
  switch (status) {
    case 'succeeded':
      return '#455B42';
    case 'running':
      return '#EA572C';
    case 'failed':
      return '#DC2626';
    case 'skipped':
    case 'cancelled':
      return '#9CA3AF';
    default:
      return 'var(--ef-border-strong)';
  }
}

export function WorkflowsPage() {
  const { authenticated } = useAuth();
  const queryClient = useQueryClient();

  const [selectedWf, setSelectedWf] = useState<WorkflowItem | null>(null);
  const [wfName, setWfName] = useState('Image Optimization Pipeline');
  const [wfDesc, setWfDesc] = useState('Upload → Resize → Compress → Output');
  const [nodes, setNodes, onNodesChange] = useNodesState<Node>(
    TEMPLATES[0].nodes.map((n) => ({
      id: n.key,
      position: { x: n.position_x, y: n.position_y },
      data: { label: `${n.label} (${n.type})`, nodeType: n.type, config: n.config, rawLabel: n.label },
    })),
  );
  const [edges, setEdges, onEdgesChange] = useEdgesState<Edge>(
    TEMPLATES[0].edges.map((e, i) => ({
      id: `e-${i}-${e.source}-${e.target}`,
      source: e.source,
      target: e.target,
      animated: false,
    })),
  );

  const [activeRunId, setActiveRunId] = useState<string | null>(null);
  const [inputArtifactId, setInputArtifactId] = useState<string>('');
  const [statusMsg, setStatusMsg] = useState<string | null>(null);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);

  const workflowsQuery = useQuery({
    queryKey: ['workflows'],
    queryFn: listWorkflows,
    enabled: authenticated,
  });

  const runsQuery = useQuery({
    queryKey: ['workflow-runs', selectedWf?.id],
    queryFn: () => listWorkflowRuns(selectedWf?.id),
    enabled: authenticated,
    refetchInterval: 4000,
  });

  const activeRunQuery = useQuery({
    queryKey: ['workflow-run', activeRunId],
    queryFn: () => getWorkflowRun(activeRunId!),
    enabled: Boolean(activeRunId),
    refetchInterval: (q) => {
      const st = q.state.data?.status;
      return st === 'succeeded' || st === 'failed' || st === 'cancelled' ? false : 1000;
    },
  });

  const onConnect = useCallback(
    (params: Connection) => setEdges((eds) => addEdge(params, eds)),
    [setEdges],
  );

  const buildDefinition = (): { nodes: WorkflowNodeDef[]; edges: WorkflowEdgeDef[] } => ({
    nodes: nodes.map((n) => ({
      key: n.id,
      type: String(n.data.nodeType || 'image.resize'),
      label: String(n.data.rawLabel || n.data.label || n.id),
      config: (n.data.config as Record<string, unknown>) || {},
      position_x: Math.round(n.position.x),
      position_y: Math.round(n.position.y),
    })),
    edges: edges.map((e) => ({
      source: e.source,
      target: e.target,
    })),
  });

  const loadTemplate = (tpl: (typeof TEMPLATES)[number]) => {
    setSelectedWf(null);
    setWfName(tpl.name);
    setWfDesc(tpl.desc);
    setNodes(
      tpl.nodes.map((n) => ({
        id: n.key,
        position: { x: n.position_x, y: n.position_y },
        data: { label: `${n.label} (${n.type})`, nodeType: n.type, config: n.config, rawLabel: n.label },
      })),
    );
    setEdges(
      tpl.edges.map((e, i) => ({
        id: `e-${i}-${e.source}-${e.target}`,
        source: e.source,
        target: e.target,
      })),
    );
    setStatusMsg(`Loaded template: ${tpl.name}`);
    setErrorMsg(null);
  };

  const loadSavedWorkflow = (wf: WorkflowItem) => {
    setSelectedWf(wf);
    setWfName(wf.name);
    setWfDesc(wf.description);
    setNodes(
      wf.definition.nodes.map((n) => ({
        id: n.key,
        position: { x: n.position_x, y: n.position_y },
        data: { label: `${n.label || n.key} (${n.type})`, nodeType: n.type, config: n.config, rawLabel: n.label || n.key },
      })),
    );
    setEdges(
      wf.definition.edges.map((e, i) => ({
        id: `e-${i}-${e.source}-${e.target}`,
        source: e.source,
        target: e.target,
      })),
    );
  };

  const addNode = (nodeType: string, label: string) => {
    const key = `${nodeType.replace('.', '_')}_${nodes.length + 1}`;
    setNodes((prev) => [
      ...prev,
      {
        id: key,
        position: { x: 120 + (prev.length % 4) * 210, y: 80 + Math.floor(prev.length / 4) * 120 },
        data: { label: `${label} (${nodeType})`, nodeType, config: {}, rawLabel: label },
      },
    ]);
  };

  const handleValidate = async () => {
    setErrorMsg(null);
    setStatusMsg(null);
    try {
      const res = await validateWorkflow(buildDefinition());
      if (res.valid) {
        setStatusMsg(`Valid DAG! Topological order: ${res.topological_order?.join(' → ')}`);
      }
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Invalid DAG');
    }
  };

  const handleSave = async () => {
    setErrorMsg(null);
    setStatusMsg(null);
    try {
      const def = buildDefinition();
      if (selectedWf) {
        const updated = await updateWorkflow(selectedWf.id, { name: wfName, description: wfDesc, definition: def });
        setSelectedWf(updated);
        setStatusMsg(`Saved ${updated.name} (version v${updated.current_version})`);
      } else {
        const created = await createWorkflow({ name: wfName, description: wfDesc, definition: def });
        setSelectedWf(created);
        setStatusMsg(`Created workflow ${created.name} (v1)`);
      }
      void queryClient.invalidateQueries({ queryKey: ['workflows'] });
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Save failed');
    }
  };

  const handleUploadInput = async (file: File | undefined) => {
    if (!file) return;
    try {
      const art = await uploadArtifact(file);
      setInputArtifactId(art.id);
      setStatusMsg(`Uploaded input artifact ${art.original_filename} (${art.id.slice(0, 8)})`);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Upload failed');
    }
  };

  const handleRun = async () => {
    if (!selectedWf) {
      setErrorMsg('Save the workflow first before running.');
      return;
    }
    setErrorMsg(null);
    try {
      const run = await startWorkflowRun(selectedWf.id, inputArtifactId || undefined);
      setActiveRunId(run.id);
      setStatusMsg(`Started workflow run ${run.id.slice(0, 8)} (${run.status})`);
      void queryClient.invalidateQueries({ queryKey: ['workflow-runs'] });
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Run failed');
    }
  };

  const handleExportJson = () => {
    const blob = new Blob([JSON.stringify({ name: wfName, description: wfDesc, definition: buildDefinition() }, null, 2)], {
      type: 'application/json',
    });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `${wfName.toLowerCase().replace(/\s+/g, '-')}.workflow.json`;
    a.click();
    URL.revokeObjectURL(url);
  };

  const nodeStatusMap = useMemo(() => {
    const m = new Map<string, string>();
    for (const nr of activeRunQuery.data?.nodes ?? []) {
      m.set(nr.node_key, nr.status);
    }
    return m;
  }, [activeRunQuery.data]);

  const styledNodes = useMemo(
    () =>
      nodes.map((n) => {
        const st = nodeStatusMap.get(n.id);
        return {
          ...n,
          style: {
            border: `2px solid ${statusBorderColor(st)}`,
            borderRadius: 12,
            padding: 10,
            fontSize: 12,
            background: 'var(--ef-surface-elevated)',
            color: 'var(--ef-ink)',
            minWidth: 165,
          },
        };
      }),
    [nodes, nodeStatusMap],
  );

  const styledEdges = useMemo(
    () =>
      edges.map((e) => ({
        ...e,
        animated: nodeStatusMap.get(e.source) === 'running' || nodeStatusMap.get(e.target) === 'running',
      })),
    [edges, nodeStatusMap],
  );

  if (!authenticated) {
    return (
      <div className="py-16 text-center space-y-4">
        <h1 className="text-display-lg text-[var(--ef-ink)]">
          Visual DAG <span className="italic">workflows.</span>
        </h1>
        <p className="text-sm text-[var(--ef-muted)]">
          Sign in or create a free local workspace to design, version, and run durable DAG workflows.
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

  return (
    <div className="space-y-8">
      <header className="flex flex-wrap items-end justify-between gap-4 border-b border-[var(--ef-border)] pb-6">
        <div>
          <span className="font-mono text-xs uppercase tracking-[0.14em] text-[var(--ef-muted)]">
            Durable DAG Orchestration · React Flow
          </span>
          <h1 className="text-display-lg mt-1 text-[var(--ef-ink)]">
            Visual <span className="italic">workflows.</span>
          </h1>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={() => void handleValidate()}
            className="inline-flex items-center gap-1.5 rounded-full border border-[var(--ef-border)] px-3.5 py-1.5 font-mono text-xs text-[var(--ef-ink)] hover:border-[var(--ef-ink)]"
          >
            <CheckCircle2 className="h-3.5 w-3.5" />
            Validate DAG
          </button>
          <button
            type="button"
            onClick={() => void handleSave()}
            className="inline-flex items-center gap-1.5 rounded-full border border-[var(--ef-sage)] px-3.5 py-1.5 font-mono text-xs text-[var(--ef-sage)] hover:bg-[var(--ef-sage)] hover:text-white"
          >
            <Save className="h-3.5 w-3.5" />
            {selectedWf ? `Save v${selectedWf.current_version + 1}` : 'Save Workflow'}
          </button>
          <button
            type="button"
            onClick={() => void handleRun()}
            className="inline-flex items-center gap-1.5 rounded-full bg-[var(--ef-accent)] px-4 py-1.5 font-mono text-xs font-medium text-white hover:opacity-90"
          >
            <Play className="h-3.5 w-3.5" />
            Run DAG
          </button>
          <button
            type="button"
            onClick={handleExportJson}
            className="inline-flex items-center gap-1.5 rounded-full border border-[var(--ef-border)] px-3 py-1.5 font-mono text-xs text-[var(--ef-muted)] hover:text-[var(--ef-ink)]"
          >
            <Download className="h-3.5 w-3.5" />
            JSON
          </button>
        </div>
      </header>

      {/* Templates & Workflow Name Bar */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div className="flex flex-wrap items-center gap-2">
          <input
            type="text"
            value={wfName}
            onChange={(e) => setWfName(e.target.value)}
            className="rounded-lg border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] px-3 py-1.5 text-sm font-medium text-[var(--ef-ink)]"
          />
          <label className="inline-flex cursor-pointer items-center gap-1.5 rounded-full border border-[var(--ef-border)] px-3 py-1.5 font-mono text-xs text-[var(--ef-muted)] hover:text-[var(--ef-ink)]">
            <Upload className="h-3.5 w-3.5" />
            {inputArtifactId ? `Input: ${inputArtifactId.slice(0, 8)}` : 'Attach Input File'}
            <input
              type="file"
              className="hidden"
              onChange={(e) => void handleUploadInput(e.target.files?.[0])}
            />
          </label>
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          <span className="font-mono text-[11px] uppercase text-[var(--ef-muted)]">Templates:</span>
          {TEMPLATES.map((t) => (
            <button
              key={t.name}
              type="button"
              onClick={() => loadTemplate(t)}
              className="inline-flex items-center gap-1 rounded-full border border-[var(--ef-border)] px-2.5 py-1 font-mono text-[11px] text-[var(--ef-muted)] hover:text-[var(--ef-ink)]"
            >
              <Wand2 className="h-3 w-3" />
              {t.name.split(' ')[0]}
            </button>
          ))}
        </div>
      </div>

      {statusMsg && <p className="font-mono text-xs text-[var(--ef-sage)]">{statusMsg}</p>}
      {errorMsg && <p className="font-mono text-xs text-red-600 dark:text-red-400">{errorMsg}</p>}

      {/* Node Palette */}
      <div className="flex flex-wrap gap-1.5">
        {NODE_PALETTE.map((item) => (
          <button
            key={item.type}
            type="button"
            onClick={() => addNode(item.type, item.label)}
            className="inline-flex items-center gap-1 rounded-md border border-[var(--ef-border)] bg-[var(--ef-surface-elevated)] px-2.5 py-1 font-mono text-[11px] text-[var(--ef-ink)] hover:border-[var(--ef-accent)]"
          >
            <Plus className="h-3 w-3 text-[var(--ef-accent)]" />
            {item.label}
          </button>
        ))}
      </div>

      {/* Interactive React Flow Canvas */}
      <div className="h-[440px] w-full overflow-hidden rounded-2xl border border-[var(--ef-border)] bg-[var(--ef-surface)]">
        <ReactFlow
          nodes={styledNodes}
          edges={styledEdges}
          onNodesChange={onNodesChange}
          onEdgesChange={onEdgesChange}
          onConnect={onConnect}
          fitView
        >
          <Background gap={18} size={1} />
          <Controls />
          <MiniMap />
        </ReactFlow>
      </div>

      {/* Live Run Status & Saved Workflows */}
      <div className="grid grid-cols-1 gap-8 lg:grid-cols-2">
        <section className="space-y-3">
          <h2 className="font-editorial text-2xl text-[var(--ef-ink)]">Saved workflows</h2>
          <div className="divide-y divide-[var(--ef-border)] border-y border-[var(--ef-border)]">
            {(workflowsQuery.data?.items ?? []).length === 0 ? (
              <p className="py-4 text-xs text-[var(--ef-muted)]">
                No saved workflows in this project yet. Click Save Workflow above.
              </p>
            ) : (
              (workflowsQuery.data?.items ?? []).map((wf) => (
                <button
                  key={wf.id}
                  type="button"
                  onClick={() => loadSavedWorkflow(wf)}
                  className="flex w-full items-center justify-between py-3 text-left text-xs hover:text-[var(--ef-accent)]"
                >
                  <div>
                    <p className="font-medium text-[var(--ef-ink)]">{wf.name}</p>
                    <p className="font-mono text-[11px] text-[var(--ef-muted)]">
                      v{wf.current_version} · {wf.definition.nodes.length} nodes · {wf.definition.edges.length} edges
                    </p>
                  </div>
                  <span className="font-mono text-[11px] text-[var(--ef-muted)]">Load →</span>
                </button>
              ))
            )}
          </div>
        </section>

        <section className="space-y-3">
          <div className="flex items-center justify-between">
            <h2 className="font-editorial text-2xl text-[var(--ef-ink)]">Execution runs</h2>
            {activeRunQuery.data?.status === 'running' && activeRunId && (
              <button
                type="button"
                onClick={() => void cancelWorkflowRun(activeRunId)}
                className="inline-flex items-center gap-1 rounded-full border border-red-500 px-3 py-1 font-mono text-xs text-red-500"
              >
                <Square className="h-3 w-3" />
                Cancel Run
              </button>
            )}
          </div>
          <div className="divide-y divide-[var(--ef-border)] border-y border-[var(--ef-border)] font-mono text-xs">
            {(runsQuery.data?.items ?? []).length === 0 ? (
              <p className="py-4 text-[var(--ef-muted)]">No workflow runs executed yet.</p>
            ) : (
              (runsQuery.data?.items ?? []).slice(0, 8).map((r) => (
                <button
                  key={r.id}
                  type="button"
                  onClick={() => setActiveRunId(r.id)}
                  className="flex w-full items-center justify-between py-2.5 text-left"
                >
                  <span className="text-[var(--ef-ink)]">{r.id.slice(0, 8)}</span>
                  <span className="text-[var(--ef-muted)]">{r.triggered_by}</span>
                  <span
                    className="rounded-full px-2 py-0.5 text-[10px] uppercase"
                    style={{
                      color: statusBorderColor(r.status),
                      border: `1px solid ${statusBorderColor(r.status)}`,
                    }}
                  >
                    {r.status}
                  </span>
                </button>
              ))
            )}
          </div>
        </section>
      </div>
    </div>
  );
}
