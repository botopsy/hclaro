import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { RemovedDialog } from './Removed';

const content = '# Removed blocks prepared with Hclaro.\n\nremoved {\n  from = aws_instance.web\n\n  lifecycle {\n    destroy = false\n  }\n}\n';
const base = { dir: '.', file: 'hclaro_removed_1234abcd.tf', content, sha256: 'a'.repeat(64), targets: [{ from: 'aws_instance.web', instances: 3, selected: 1 }], needsAck: true, issues: [], blocked: false };
const unacked = { ...base, blocked: true, issues: [{ code: 'instances_unacknowledged', severity: 'error', message: 'A removed block covers every instance.' }] };
let posts: { url: string; body: Record<string, unknown> }[] = [];
function serve(answer: (url: string, body: Record<string, unknown>) => Response | undefined) {
  posts = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    if (url.endsWith('/session')) return Response.json({ csrfToken: 'e'.repeat(64) });
    const body = init?.body ? JSON.parse(String(init.body)) : {};
    if (init?.method === 'POST') posts.push({ url, body });
    return answer(url, body) ?? Response.json({ error: 'route_not_found' }, { status: 404 });
  }));
}
const dialog = (props: Partial<Parameters<typeof RemovedDialog>[0]> = {}) => render(<QueryClientProvider client={new QueryClient()}><RemovedDialog scope={{ kind: 'launch' }} addresses={['aws_instance.web[1]']} onClose={() => {}} onWritten={() => {}} {...props} /></QueryClientProvider>);
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

describe('Stop managing dialog', () => {
  it('needs the all-instances acknowledgement, then the file consent, then writes and hands over to the plan', async () => {
    serve((url, body) => url.endsWith('/removals/preview') ? Response.json(body.acknowledgeInstances ? { ...base, issues: [], blocked: false } : unacked) : url.endsWith('/removals') ? Response.json({ dir: '.', file: base.file, sha256: base.sha256 }, { status: 201 }) : undefined);
    const written = vi.fn();
    dialog({ onWritten: written });
    const ack = await screen.findByRole('checkbox', { name: /I understand all 3 instances will be forgotten/ });
    expect(screen.queryByRole('checkbox', { name: /to this project/ })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Write file and plan' })).toBeDisabled();
    await userEvent.click(ack);
    const pre = await screen.findByLabelText(`Contents of ${base.file}`);
    expect(pre.textContent).toContain('destroy = false');
    expect(pre.textContent).not.toContain('[1]');
    const write = screen.getByRole('button', { name: 'Write file and plan' });
    expect(write).toBeDisabled();
    await userEvent.click(await screen.findByRole('checkbox', { name: /Write .* to this project/ }));
    await userEvent.click(write);
    await vi.waitFor(() => expect(written).toHaveBeenCalledWith(base.file));
    expect(posts.at(-1)).toMatchObject({ url: expect.stringMatching(/\/removals$/), body: { addresses: ['aws_instance.web[1]'], acknowledgeInstances: true, previewSha256: base.sha256, acknowledgeWrite: true } });
  });
  it('explains that the resource block must go first, names the file and re-checks on demand', async () => {
    let calls = 0;
    serve(url => url.endsWith('/removals/preview') ? (calls++, Response.json({ ...base, needsAck: false, blocked: true, issues: [{ code: 'from_in_config', severity: 'error', message: 'aws_instance.web is still declared in main.tf (line 4).' }] })) : undefined);
    dialog();
    expect(await screen.findByText(/still declared in main\.tf \(line 4\)/)).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: /Step 1: remove it from configuration/ })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Write file and plan' })).toBeDisabled();
    await userEvent.click(screen.getByRole('button', { name: /Check again/ }));
    await vi.waitFor(() => expect(calls).toBe(2));
    expect(posts.every(p => p.url.endsWith('/removals/preview'))).toBe(true);
  });
});
