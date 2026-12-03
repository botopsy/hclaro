import { useRef, useState } from 'react';
import { Eye, EyeOff, LoaderCircle, LockKeyhole } from 'lucide-react';
import { send } from '../api';
import type { OutputValue } from '../types';
import { Button } from '../components/ui/button';
import { CopyButton } from '../components/CopyButton';
import { errorMessage } from '../lib/errorMessage';

// Output values of an open Hub context, read only on click and kept in component memory:
// never in the query cache or storage. open returns the context to read from.
export function useOutputValues(open: () => Promise<string>) {
  const context = useRef('');
  const [values, setValues] = useState<OutputValue[]>();
  const [unlisted, setUnlisted] = useState(0);
  const [revealed, setRevealed] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  async function run(name: string, read: (root: string) => Promise<void>) {
    setBusy(name);
    setError('');
    try {
      context.current ||= await open();
      await read(`contexts/${context.current}/outputs`);
    } catch (e) {
      // The next click opens the context again.
      context.current = '';
      setError(errorMessage(e));
    } finally {
      setBusy('');
    }
  }
  const show = () => run('*', async root => {
    const r = await send<{ outputs: OutputValue[]; unlisted: number }>('POST', `${root}/values`, {});
    setValues(r.outputs);
    setUnlisted(r.unlisted);
    setRevealed({});
  });
  const reveal = (name: string) => run(name, async root => {
    const r = await send<{ value: string }>('POST', `${root}/${encodeURIComponent(name)}/reveal`, {});
    setRevealed(current => ({ ...current, [name]: r.value }));
  });
  const hide = (name: string) => setRevealed(current => Object.fromEntries(Object.entries(current).filter(([n]) => n !== name)));
  return { values, unlisted, revealed, busy, error, show, reveal, hide };
}

export function OutputValueCell({ item, outputs: o }: { item: OutputValue; outputs: ReturnType<typeof useOutputValues> }) {
  const name = item.name;
  const full = o.revealed[name];
  if (full !== undefined) return <><code className="mono revealed-value">{full}</code> <CopyButton value={full} label={`Copy value of ${name}`} iconOnly /> <Button type="button" variant="ghost" size="icon" aria-label="Hide" title="Hide" onClick={() => o.hide(name)}><EyeOff size={12} aria-hidden="true" /></Button></>;
  if (item.hidden) return <><span className="redacted"><LockKeyhole size={11} />hidden</span> <Button type="button" variant="ghost" size="icon" aria-label={`Reveal ${name}`} title="Reveal" onClick={() => void o.reveal(name)} disabled={!!o.busy}>{o.busy === name ? <LoaderCircle className="spin" size={12} /> : <Eye size={12} aria-hidden="true" />}</Button></>;
  return <><code className="mono revealed-value">{item.value}{item.truncated && '…'}</code> {!item.truncated && <CopyButton value={item.value || ''} label={`Copy value of ${name}`} iconOnly />}</>;
}
