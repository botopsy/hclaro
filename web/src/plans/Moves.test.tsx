import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MovedDialog, MoveSuggestions } from './Moves';
import { ApplyDialog } from './ApplyDialog';
import type { MoveSuggestion, Plan, PreflightReport } from '../types';

const high: MoveSuggestion = { from: 'aws_s3_bucket.logs', to: 'aws_s3_bucket.app_logs', type: 'aws_s3_bucket', confidence: 'high', reasons: ['same_identity_attribute', 'renamed_in_module'] };
const medium: MoveSuggestion = { from: 'aws_s3_bucket.a', to: 'aws_s3_bucket.b', type: 'aws_s3_bucket', confidence: 'medium', reasons: ['most_attributes_equal'] };
const content = '# Moved blocks prepared with Hclaro.\n\nmoved {\n  from = aws_s3_bucket.logs\n  to   = aws_s3_bucket.app_logs\n}\n';
const preview = { dir: '.', file: 'hclaro_moved_1234abcd.tf', content, sha256: 'a'.repeat(64), issues: [], blocked: false };
let posts: { url: string; body: Record<string, unknown> }[] = [];
function serve(answer: (url: string) => Response | undefined) {
  posts = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    if (url.endsWith('/session')) return Response.json({ csrfToken: 'e'.repeat(64) });
    if (init?.method === 'POST') posts.push({ url, body: JSON.parse(String(init.body)) });
    return answer(url) ?? Response.json({ error: 'route_not_found' }, { status: 404 });
  }));
}
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

describe('Possible renames', () => {
  it('lists suggestions with confidence and reason words, never values', () => {
    const review = vi.fn();
    render(<MoveSuggestions suggestions={[high, medium]} canWrite onReview={review} />);
    expect(screen.getByText(/2 deletes look like renames/)).toBeInTheDocument();
    expect(screen.getByText('high confidence')).toBeInTheDocument();
    expect(screen.getByText('same name attribute, renamed in the same module')).toBeInTheDocument();
    return userEvent.click(screen.getAllByRole('button', { name: 'Review moved block…' })[0]).then(() => expect(review).toHaveBeenCalledWith([high]));
  });
  it('renders nothing without suggestions', () => {
    const { container } = render(<MoveSuggestions suggestions={[]} canWrite onReview={() => {}} />);
    expect(container).toBeEmptyDOMElement();
  });
  it('previews the exact file, writes only after the checkbox, then offers a plan', async () => {
    serve(url => url.endsWith('/moves/preview') ? Response.json(preview) : url.endsWith('/moves') ? Response.json({ dir: '.', file: preview.file, sha256: preview.sha256 }, { status: 201 }) : undefined);
    const run = vi.fn();
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><MovedDialog scope={{ kind: 'launch' }} initial={[high]} onClose={() => {}} onRunPlan={run} /></QueryClientProvider>);
    const pre = await screen.findByLabelText(`Contents of ${preview.file}`);
    expect(pre.textContent).toContain('from = aws_s3_bucket.logs');
    const write = screen.getByRole('button', { name: 'Write file' });
    expect(write).toBeDisabled();
    await userEvent.click(screen.getByRole('checkbox', { name: /Write .* to this project/ }));
    await userEvent.click(write);
    await screen.findByText(/was written\. Nothing was planned or applied/);
    expect(posts.at(-1)).toMatchObject({ url: expect.stringMatching(/\/moves$/), body: { pairs: [{ from: high.from, to: high.to }], previewSha256: preview.sha256, acknowledgeWrite: true } });
    expect(run).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', { name: 'Run plan…' }));
    expect(run).toHaveBeenCalled();
  });
  it('shows a refusal under the preview and offers no write', async () => {
    serve(url => url.endsWith('/moves/preview') ? Response.json({ ...preview, blocked: true, issues: [{ code: 'from_in_config', severity: 'error', message: 'aws_s3_bucket.logs still exists in main.tf.' }] }) : undefined);
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><MovedDialog scope={{ kind: 'launch' }} initial={[high]} onClose={() => {}} /></QueryClientProvider>);
    expect(await screen.findByText(/still exists in main\.tf/)).toBeInTheDocument();
    expect(screen.queryByRole('checkbox', { name: /to this project/ })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Write file' })).toBeDisabled();
  });
  it('asks for a separate acknowledgement in the apply dialog while a high-confidence rename exists', async () => {
    const plan = { id: 'a'.repeat(32), engine: 'terraform', workspace: 'demo', moveSuggestions: [high, medium], apply: { available: true } } as unknown as Plan;
    const report = { planId: plan.id, generatedAt: 'x', expiresAt: '2099-01-01T00:00:00Z', context: { project: 'p', engine: 'terraform', engineVersion: '1', workspace: 'demo', backend: 'local', executionMode: 'local-cli', planKind: 'plan', planCreatedAt: 'x', artifactSha256: 'c'.repeat(64), fingerprint: 'd'.repeat(16), varFiles: [] }, checks: [], blocked: false, blockers: 0, acknowledge: [], policy: { source: 'default', version: 1, valid: true, rules: {} }, identity: { state: 'not_requested' }, binding: 'b'.repeat(64), phrase: '', command: ['terraform', 'apply'] } as unknown as PreflightReport;
    serve(url => url.endsWith('/preflight') ? Response.json(report) : undefined);
    render(<ApplyDialog plan={plan} scope={{ kind: 'launch' }} onStarted={() => {}} onClose={() => {}} />);
    const apply = await screen.findByRole('button', { name: /^Apply (plan|\d+ changes?)$/ });
    await waitFor(() => expect(screen.getByRole('checkbox', { name: /deletes are not renames/ })).toBeEnabled());
    expect(apply).toBeDisabled();
    await userEvent.click(screen.getByRole('checkbox', { name: /deletes are not renames/ }));
    expect(apply).toBeEnabled();
    expect(screen.queryByText('aws_s3_bucket.a')).not.toBeInTheDocument();
  });
});
