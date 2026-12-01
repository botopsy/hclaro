import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { ArrowRight, Check, Copy, FilePlus2, LoaderCircle, Play, ShieldCheck, TriangleAlert } from 'lucide-react';
import { send } from '../api';
import type { MoveSuggestion, MovedPreview } from '../types';
import { Button } from '../components/ui/button';
import { Dialog } from '../components/Dialog';
import { scopeKey, scopedPath, type PlanScope } from '../lib/scope';
import { errorMessage } from '../lib/errorMessage';

// Fixed reason codes from internal/plan/moves.go, worded here. Values are never part of them.
const reasonText: Record<string, string> = {
  same_identity_attribute: 'same name attribute',
  most_attributes_equal: 'most attributes equal',
  index_added: 'index added',
  index_removed: 'index removed',
  index_changed: 'index changed',
  moved_into_module: 'moved into or out of a module',
  renamed_in_module: 'renamed in the same module'
};
export const reasonLabel = (code: string) => reasonText[code] ?? code;

// Addresses of the deletes and creates a suggestion explains, for the "Possible rename" chip.
export function suggestedAddresses(suggestions: MoveSuggestion[] | undefined) {
  return new Set((suggestions ?? []).flatMap(s => [s.from, s.to]));
}

// True while a plan holds a high-confidence suggestion: applying it destroys and recreates the object.
export const hasHighSuggestion = (suggestions: MoveSuggestion[] | undefined) => !!suggestions?.some(s => s.confidence === 'high');

export const movesAnchor = 'possible-renames';

// A card above the change list: deletes that look like renames, and a way to write the moved
// blocks (a new file, reviewed first). Nothing is applied from here.
export function MoveSuggestions({ suggestions, canWrite, onReview }: { suggestions: MoveSuggestion[]; canWrite: boolean; onReview: (selected: MoveSuggestion[]) => void }) {
  if (!suggestions.length) return null;
  return <section id={movesAnchor} className="replace-summary move-suggestions" aria-label="Possible renames">
   <h2><TriangleAlert size={15} aria-hidden="true" />{suggestions.length} delete{suggestions.length === 1 ? ' looks' : 's look'} like {suggestions.length === 1 ? 'a rename' : 'renames'}. Applying would destroy and recreate {suggestions.length === 1 ? 'it' : 'them'}.</h2>
   <ul>{suggestions.map(s => <li key={s.from + s.to}>
    <code>{s.from}</code><ArrowRight size={12} aria-hidden="true" /><code>{s.to}</code>
    <span className={`flag ${s.confidence === 'high' ? 'destroy' : ''}`}>{s.confidence} confidence</span>
    <span className="muted">{s.reasons.map(reasonLabel).join(', ')}</span>
    {canWrite && <Button variant="outline" size="small" onClick={() => onReview([s])}>Review moved block…</Button>}
   </li>)}</ul>
   <p className="muted">A <code>moved</code> block tells the engine the object only changed address, so the plan updates state instead of deleting it. Hclaro adds the block as a new file you review first; it never edits your existing files.{canWrite && suggestions.length > 1 && <> <Button variant="ghost" size="small" onClick={() => onReview(suggestions)}>Review all {suggestions.length}…</Button></>}</p>
  </section>;
}

// The review dialog (as the import stepper): the pairs, the exact file content, where it goes,
// then an explicit write. Writing plans nothing; "Run plan…" opens the normal run dialog.
export function MovedDialog({ scope, initial, onClose, onRunPlan }: { scope: PlanScope; initial: MoveSuggestion[]; onClose: () => void; onRunPlan?: () => void }) {
  const [chosen, setChosen] = useState(() => new Set(initial.map(s => s.from + '\0' + s.to)));
  const pairs = initial.filter(s => chosen.has(s.from + '\0' + s.to)).map(s => ({ from: s.from, to: s.to }));
  // Checking is a POST with no side effects; the answer is kept only while this dialog is open.
  const check = useQuery({ queryKey: ['moves-preview', scopeKey(scope), JSON.stringify(pairs)], queryFn: () => send<MovedPreview>('POST', scopedPath(scope, 'moves/preview'), { pairs }), enabled: pairs.length > 0, retry: false, gcTime: 0, staleTime: 0 });
  const preview = check.data;
  // The consent belongs to one reviewed preview: any other selection or file needs it again.
  const [consentFor, setConsentFor] = useState('');
  const consent = !!preview && consentFor === preview.sha256;
  const [error, setError] = useState('');
  const [writing, setWriting] = useState(false);
  const [written, setWritten] = useState<string>();
  const where = preview ? (preview.dir === '.' ? preview.file : `${preview.dir}/${preview.file}`) : '';
  const errors = preview?.issues.filter(i => i.severity === 'error') ?? [];
  async function write() {
    if (!preview) return;
    setWriting(true);
    setError('');
    try {
      await send('POST', scopedPath(scope, 'moves'), { pairs, previewSha256: preview.sha256, acknowledgeWrite: true });
      setWritten(where);
    } catch (e) {
      setError(errorMessage(e, 'The file could not be written.'));
      setConsentFor('');
      void check.refetch();
    } finally {
      setWriting(false);
    }
  }
  if (written) return <Dialog title="Moved blocks written" onClose={onClose} footer={<><Button variant="ghost" onClick={onClose}>Close</Button>{onRunPlan && <Button onClick={() => { onClose(); onRunPlan(); }}><Play size={14} />Run plan…</Button>}</>}>
   <p role="status"><Check size={14} aria-hidden="true" /> <code>{written}</code> was written. Nothing was planned or applied. Run a new plan: it should show the renamed {pairs.length === 1 ? 'object' : 'objects'} as moved instead of deleted and created.</p>
  </Dialog>;
  return <Dialog title="Review moved block" wide onClose={() => !writing && onClose()} footer={<>
   <Button variant="ghost" onClick={onClose} disabled={writing}>Cancel</Button>
   <Button onClick={() => void write()} disabled={!preview || preview.blocked || !consent || writing}><FilePlus2 size={14} />{writing ? 'Writing…' : 'Write file'}</Button>
  </>}>
   {initial.length > 1 && <fieldset className="move-pairs"><legend>Renames to include</legend>{initial.map(s => {
    const id = s.from + '\0' + s.to;
    return <label className="check" key={id}><input type="checkbox" checked={chosen.has(id)} onChange={e => setChosen(prev => { const next = new Set(prev); if (e.target.checked) next.add(id); else next.delete(id); return next; })} /><span><code>{s.from}</code> → <code>{s.to}</code></span></label>;
   })}</fieldset>}
   {check.isPending && pairs.length > 0 && <p role="status"><LoaderCircle className="spin" size={13} /> Checking configuration…</p>}
   {errors.length > 0 && <ul className="import-issues" role="alert" aria-label="Problems to fix">{errors.map(i => <li key={i.code + i.message} className="issue-error"><TriangleAlert size={14} aria-hidden="true" /><span><strong>Cannot write yet.</strong> {i.message}</span></li>)}</ul>}
   {preview && preview.content && <div className="file-diff">
    <div className="file-diff-header"><span><FilePlus2 size={13} /><code>{where}</code> (new)</span><Button variant="ghost" size="icon" aria-label="Copy moved blocks" onClick={() => void navigator.clipboard?.writeText(preview.content)}><Copy size={13} /></Button></div>
    <pre aria-label={`Contents of ${where}`}>{preview.content.trimEnd().split('\n').map((line, i) => <span key={i} className="diff-line-added"><span aria-hidden="true">+ </span>{line}{'\n'}</span>)}</pre>
   </div>}
   {preview && !preview.blocked && <>
    <p className="info-line"><ShieldCheck size={13} aria-hidden="true" /><span>Adds one new file. Existing files are never changed. To back out, delete it. Nothing is planned or applied until you start a plan.</span></p>
    <label className="check consent"><input type="checkbox" checked={consent} onChange={e => setConsentFor(e.target.checked && preview ? preview.sha256 : '')} /><span>Write <code>{where}</code> to this project</span></label>
   </>}
   {(error || check.error) && <p className="dialog-error" role="alert">{error || errorMessage(check.error, 'The moved blocks could not be checked.')}</p>}
  </Dialog>;
}
