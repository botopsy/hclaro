import { useState } from 'react';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { Copy, FilePlus2, LoaderCircle, RefreshCw, ShieldCheck, TriangleAlert } from 'lucide-react';
import { send } from '../api';
import type { RemovedPreview } from '../types';
import { Button } from '../components/ui/button';
import { Dialog } from '../components/Dialog';
import { scopeKey, scopedPath, type PlanScope } from '../lib/scope';
import { errorMessage } from '../lib/errorMessage';

export const removedMaxSelection = 50;
export const removedUnsupported = 'Needs Terraform 1.7 or OpenTofu 1.7 or later.';

// Stop managing (M36-02): the selected addresses become `removed` blocks with destroy = false in
// a new file. Same layout as the moved-block review: the blocks, where they go, an explicit write,
// then the normal run dialog. Hclaro never edits the user's own resource blocks.
export function RemovedDialog({ scope, addresses, onClose, onWritten }: { scope: PlanScope; addresses: string[]; onClose: () => void; onWritten: (file: string) => void }) {
  const [ack, setAck] = useState(false);
  // Checking is a POST with no side effects; the answer is kept only while this dialog is open.
  const check = useQuery({ queryKey: ['removals-preview', scopeKey(scope), JSON.stringify(addresses), ack], queryFn: () => send<RemovedPreview>('POST', scopedPath(scope, 'removals/preview'), { addresses, acknowledgeInstances: ack }), retry: false, gcTime: 0, staleTime: 0, placeholderData: keepPreviousData });
  const preview = check.data;
  // The consent belongs to one reviewed preview: any other selection or file needs it again.
  const [consentFor, setConsentFor] = useState('');
  const consent = !!preview && consentFor === preview.sha256;
  const [error, setError] = useState('');
  const [writing, setWriting] = useState(false);
  const where = preview ? (preview.dir === '.' ? preview.file : `${preview.dir}/${preview.file}`) : '';
  const errors = preview?.issues.filter(i => i.severity === 'error' && i.code !== 'instances_unacknowledged') ?? [];
  const inConfig = errors.filter(i => i.code === 'from_in_config');
  const forgotten = preview?.targets.reduce((n, t) => n + t.instances, 0) ?? 0;
  const hidden = preview?.targets.filter(t => t.instances > t.selected && !t.from.startsWith('module.')) ?? [];
  const hiddenTotal = hidden.reduce((n, t) => n + t.instances, 0);
  async function write() {
    if (!preview) return;
    setWriting(true);
    setError('');
    try {
      await send('POST', scopedPath(scope, 'removals'), { addresses, acknowledgeInstances: ack, previewSha256: preview.sha256, acknowledgeWrite: true });
      onClose();
      onWritten(where);
    } catch (e) {
      setError(errorMessage(e, 'The file could not be written.'));
      setConsentFor('');
      void check.refetch();
    } finally {
      setWriting(false);
    }
  }
  return <Dialog title="Stop managing" wide onClose={() => !writing && onClose()} footer={<>
   <Button variant="ghost" onClick={onClose} disabled={writing}>Cancel</Button>
   <Button onClick={() => void write()} disabled={!preview || preview.blocked || !consent || writing}><FilePlus2 size={14} />{writing ? 'Writing…' : 'Write file and plan'}</Button>
  </>}>
   <p>Terraform will forget {forgotten === 1 ? 'this object' : 'these objects'} and <strong>leave {forgotten === 1 ? 'it' : 'them'} running</strong>. The next plan shows only <em>forget</em> actions; nothing is destroyed.</p>
   {check.isPending && <p role="status"><LoaderCircle className="spin" size={13} /> Checking configuration and state…</p>}
   {preview && <ul className="removed-targets" aria-label="Affected addresses">{preview.targets.map(t => <li key={t.from}><code>{t.from}</code> <span className="muted">{t.instances} instance{t.instances === 1 ? '' : 's'} in state</span></li>)}</ul>}
   {inConfig.length > 0 && <section aria-label="Step 1: remove the resource from configuration"><h3>Step 1: remove it from configuration</h3>
    <p>A <code>removed</code> block only works once the declaration is gone. Delete or comment it out yourself; Hclaro does not edit your <code>.tf</code> files.</p>
    <ul className="import-issues" role="alert">{inConfig.map(i => <li key={i.message} className="issue-error"><TriangleAlert size={14} aria-hidden="true" /><span>{i.message}</span></li>)}</ul>
    <Button variant="outline" size="small" onClick={() => void check.refetch()} disabled={check.isFetching}><RefreshCw size={13} />Check again</Button>
   </section>}
   {errors.length > inConfig.length && <ul className="import-issues" role="alert" aria-label="Problems to fix">{errors.filter(i => i.code !== 'from_in_config').map(i => <li key={i.code + i.message} className="issue-error"><TriangleAlert size={14} aria-hidden="true" /><span><strong>Cannot write yet.</strong> {i.message}</span></li>)}</ul>}
   {preview?.needsAck && <label className="check consent"><input type="checkbox" checked={ack} onChange={e => { setAck(e.target.checked); setConsentFor(''); }} /><span>I understand all {hiddenTotal} instances will be forgotten ({hidden.map(t => `${t.from}: ${t.instances}`).join(', ')}), not only the {hidden.reduce((n, t) => n + t.selected, 0)} selected.</span></label>}
   {preview && preview.content && <div className="file-diff">
    <div className="file-diff-header"><span><FilePlus2 size={13} /><code>{where}</code> (new)</span><Button variant="ghost" size="icon" aria-label="Copy removed blocks" onClick={() => void navigator.clipboard?.writeText(preview.content)}><Copy size={13} /></Button></div>
    <pre aria-label={`Contents of ${where}`}>{preview.content.trimEnd().split('\n').map((line, i) => <span key={i} className="diff-line-added"><span aria-hidden="true">+ </span>{line}{'\n'}</span>)}</pre>
   </div>}
   {preview && !preview.blocked && <>
    <p className="info-line"><ShieldCheck size={13} aria-hidden="true" /><span>Adds one new file with <code>destroy = false</code>; existing files are never changed. To back out, delete it. Nothing is planned or applied until you start a plan and approve it.</span></p>
    <label className="check consent"><input type="checkbox" checked={consent} onChange={e => setConsentFor(e.target.checked ? preview.sha256 : '')} /><span>Write <code>{where}</code> to this project</span></label>
   </>}
   {(error || check.error) && <p className="dialog-error" role="alert">{error || errorMessage(check.error, 'The removed blocks could not be checked.')}</p>}
  </Dialog>;
}
