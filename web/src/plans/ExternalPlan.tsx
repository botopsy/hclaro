import { useRef, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { FileUp, LoaderCircle, X } from 'lucide-react';
import { api, download, send, upload } from '../api';
import type { Plan } from '../types';
import { Button } from '../components/ui/button';
import { ErrorState } from '../components/ErrorState';
import { errorMessage } from '../lib/errorMessage';
import { launchScope, type PlanScope } from '../lib/scope';
import { PlanReview } from './PlanReview';
import { navigate } from '../router';
import { globalPages } from '../navigation/config';

type Copy = (value: string, label: string) => Promise<void>;
type StateMatch = { available: boolean; found: number; total: number; planEngineVersion: string; workspaceEngineVersion: string; workspaceEngine: string };

// OpenPlanFile picks (or takes a dropped) `show -json` file and sends its bytes to the local
// server, which parses and redacts it in memory. The file is read nowhere else.
export function OpenPlanFile({ onOpened, variant = 'outline' }: { onOpened: (plan: Plan) => void; variant?: 'outline' | 'default' | 'ghost' }) {
  const input = useRef<HTMLInputElement>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [over, setOver] = useState(false);
  async function open(file: File | undefined) {
    if (!file) return;
    setBusy(true);
    setError('');
    try {
      onOpened(await upload<Plan>(`external-plans?name=${encodeURIComponent(file.name)}`, file));
    } catch (e) {
      setError(errorMessage(e, 'The plan file could not be opened.'));
    } finally {
      setBusy(false);
      if (input.current) input.current.value = '';
    }
  }
  return <div className={`open-plan-file ${over ? 'dragging' : ''}`} onDragOver={e => { e.preventDefault(); setOver(true); }} onDragLeave={() => setOver(false)} onDrop={e => { e.preventDefault(); setOver(false); void open(e.dataTransfer.files[0]); }}>
   <input ref={input} type="file" accept=".json,application/json" hidden aria-label="Plan file" onChange={e => void open(e.target.files?.[0])} />
   <Button variant={variant} onClick={() => input.current?.click()} disabled={busy} title="Open the output of `terraform show -json <planfile>`, read-only. Nothing is written to disk.">{busy ? <><LoaderCircle className="spin" size={14} />Opening…</> : <><FileUp size={14} />Open plan file…</>}</Button>
   {error && <p className="dialog-error" role="alert">{error}</p>}
  </div>;
}

// ExternalPlanReview shows one plan made elsewhere in the Plan Review page. scope is the open
// workspace, if any: it carries Review with AI and the state comparison note; without one
// (Hub "No project", --review-plan) neither is offered.
export function ExternalPlanReview({ id, scope, copy, onClosed }: { id: string; scope?: PlanScope; copy: Copy; onClosed: () => void }) {
  const client = useQueryClient();
  const plan = useQuery({ queryKey: ['external-plan', id], queryFn: () => api<Plan>(`external-plans/${id}`), retry: false });
  const match = useQuery({
    queryKey: ['external-plan-match', id, scope?.kind === 'context' ? scope.contextId : 'launch'],
    queryFn: () => api<StateMatch>(`external-plans/${id}/state-match${scope?.kind === 'context' ? `?context=${scope.contextId}` : ''}`),
    enabled: !!scope && plan.isSuccess,
    retry: false
  });
  const [error, setError] = useState('');
  async function run(action: () => Promise<unknown>) {
    setError('');
    try {
      await action();
    } catch (e) {
      setError(errorMessage(e, 'This could not be done.'));
    }
  }
  if (plan.isPending) return <div className="empty-state" role="status"><LoaderCircle className="spin" /><p>Opening the plan…</p></div>;
  if (plan.error) return <ErrorState title="This plan is no longer open" message={plan.error.message} />;
  const p = plan.data;
  const m = match.data;
  return <div className="external-plan">
   <div className="tool-actions external-actions">
    <Button variant="outline" size="small" onClick={() => void run(() => download(`external-plans/${id}/export?format=markdown`, 'hclaro-external-plan.md'))}>Export Markdown</Button>
    <Button variant="outline" size="small" onClick={() => void run(() => download(`external-plans/${id}/export?format=json`, 'hclaro-external-plan.json'))}>Export JSON</Button>
    <Button variant="ghost" size="small" onClick={() => void run(async () => {
      await send('POST', `external-plans/${id}/close`, {});
      client.removeQueries({ queryKey: ['external-plan', id] });
      onClosed();
    })}><X size={14} />Close plan</Button>
   </div>
   {error && <p className="dialog-error" role="alert">{error}</p>}
   {m?.available && m.total > 0 && <p className="info-line" role="status">{m.found} of {m.total} existing object{m.total === 1 ? '' : 's'} in this plan {m.total === 1 ? 'was' : 'were'} found in this workspace's state{m.planEngineVersion !== m.workspaceEngineVersion ? `. The plan was made with engine ${m.planEngineVersion}; this workspace uses ${m.workspaceEngineVersion}` : ''}. This is only a comparison of addresses.</p>}
   <PlanReview plan={p} copy={copy} scope={scope ?? launchScope} aiAvailable={!!scope} />
  </div>;
}

// The page of a plan opened outside any workspace (Projects, or --review-plan): no Review with
// AI and no state comparison, because there is no workspace to belong to.
export function ExternalPlanPage({ id, copy }: { id: string; copy: Copy }) {
  return <ExternalPlanReview id={id} copy={copy} onClosed={() => navigate(globalPages.hub.path)} />;
}
