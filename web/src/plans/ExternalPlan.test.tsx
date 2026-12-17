import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ExternalPlanReview, OpenPlanFile } from './ExternalPlan';
import type { Plan } from '../types';

const plan = {
  id: 'a'.repeat(32), operationId: '', createdAt: '2026-12-01T10:00:00Z', timestamp: '2026-12-01T10:00:00Z', engine: '', engineVersion: '1.9.8', currentEngineVersion: '1.9.8', workspace: '', varFiles: [],
  formatVersion: '1.2', errored: false, summary: { create: 1, delete: 1 }, imports: 0, kind: 'plan', replace: [], destructive: true, artifactSha256: '', fingerprint: '', contextChanged: false,
  changes: [{ id: 'b'.repeat(32), address: 'aws_s3_bucket.new', type: 'aws_s3_bucket', action: 'create', mode: 'managed' }, { id: 'c'.repeat(32), address: 'aws_s3_bucket.old', type: 'aws_s3_bucket', action: 'delete', mode: 'managed' }],
  drift: [], outputs: [{ name: 'url', action: 'create', actions: ['create'] }], warnings: [],
  moveSuggestions: [{ from: 'aws_s3_bucket.old', to: 'aws_s3_bucket.new', type: 'aws_s3_bucket', confidence: 'high', reasons: ['same_identity_attribute'] }],
  apply: { available: false, code: 'external_plan', reason: 'This plan was made elsewhere. Hclaro did not run this plan and cannot apply it.', artifactRetained: false },
  external: { name: 'ci-plan.json', engineLabel: 'Terraform or OpenTofu', version: '1.9.8', madeAt: '2026-12-01T10:00:00Z', openedAt: '2026-12-01T10:05:00Z', expiresAt: '2026-12-01T11:05:00Z' }
} as unknown as Plan;
let requests: { method: string; url: string; body?: unknown }[] = [];
function serve(answer: (url: string, init?: RequestInit) => Response | undefined) {
  requests = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    if (url.endsWith('/session')) return Response.json({ csrfToken: 'e'.repeat(64) });
    requests.push({ method: init?.method ?? 'GET', url, body: init?.body });
    return answer(url, init) ?? Response.json({ error: 'route_not_found' }, { status: 404 });
  }));
}
const client = () => new QueryClient({ defaultOptions: { queries: { retry: false } } });
const review = (scope?: { kind: 'context'; contextId: string }, onClosed = () => {}) => render(<QueryClientProvider client={client()}><ExternalPlanReview id={plan.id} scope={scope} copy={async () => {}} onClosed={onClosed} /></QueryClientProvider>);
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

describe('External plan review', () => {
  it('says the plan is read-only and hides every action that could change something', async () => {
    serve(url => url.endsWith('/ai/settings') ? Response.json({ enabled: true }) : url.endsWith(`/external-plans/${plan.id}`) ? Response.json(plan) : undefined);
    review();
    expect(await screen.findByText('External plan · read-only.')).toBeInTheDocument();
    expect(screen.getByText(/Hclaro did not run this plan and cannot apply it\./)).toBeInTheDocument();
    for (const name of [/Review and apply/, /Run (new )?plan/, /Discard/, /Cost estimate/, /Review moved block/, /Review with AI/, /View in drift|Open drift/i]) {
      expect(screen.queryByRole('button', { name })).not.toBeInTheDocument();
      expect(screen.queryByRole('tab', { name })).not.toBeInTheDocument();
    }
    expect(screen.queryByText(/Possible renames|look like renames/)).not.toBeInTheDocument();
    expect(screen.getByRole('tab', { name: /Changed outside/ })).toBeInTheDocument();
    expect(screen.queryByText(/Saved plan SHA-256|Execution context/)).not.toBeInTheDocument();
  });
  it('keeps Review with AI inside a workspace only', async () => {
    serve(url => url.endsWith('/ai/settings') ? Response.json({ enabled: true }) : url.includes(`/external-plans/${plan.id}/state-match`) ? Response.json({ available: true, found: 1, total: 2, planEngineVersion: '1.9.8', workspaceEngineVersion: '1.9.8', workspaceEngine: 'terraform' }) : url.endsWith(`/external-plans/${plan.id}`) ? Response.json(plan) : undefined);
    review({ kind: 'context', contextId: 'f'.repeat(64) });
    expect(await screen.findByRole('button', { name: /Review with AI/ })).toBeInTheDocument();
    expect(await screen.findByText(/1 of 2 existing objects in this plan were found in this workspace's state/)).toBeInTheDocument();
    expect(requests.some(r => r.url.includes(`state-match?context=${'f'.repeat(64)}`))).toBe(true);
  });
  it('exports through authenticated downloads and closes on request', async () => {
    serve((url, init) => url.endsWith(`/external-plans/${plan.id}`) ? Response.json(plan) : url.includes('/export') ? new Response('# x') : url.endsWith('/close') && init?.method === 'POST' ? Response.json({ closed: true }) : undefined);
    vi.stubGlobal('URL', Object.assign(URL, { createObjectURL: () => 'blob:x', revokeObjectURL: () => {} }));
    const closed = vi.fn();
    review(undefined, closed);
    await userEvent.click(await screen.findByRole('button', { name: 'Export Markdown' }));
    await userEvent.click(screen.getByRole('button', { name: 'Export JSON' }));
    await vi.waitFor(() => expect(requests.filter(r => r.url.includes('/export')).map(r => r.url.split('?')[1])).toEqual(['format=markdown', 'format=json']));
    await userEvent.click(screen.getByRole('button', { name: /Close plan/ }));
    await vi.waitFor(() => expect(closed).toHaveBeenCalled());
    expect(requests.at(-1)).toMatchObject({ method: 'POST', url: expect.stringMatching(/\/close$/) });
  });
  it('shows a plan that is no longer kept', async () => {
    serve(() => Response.json({ error: 'plan_not_found' }, { status: 404 }));
    review();
    expect(await screen.findByText('This plan is no longer open')).toBeInTheDocument();
  });
});

describe('Open plan file', () => {
  it('sends the raw file with its name and hands over the opened plan', async () => {
    serve(url => url.includes('/external-plans?name=') ? Response.json(plan, { status: 201 }) : undefined);
    const opened = vi.fn();
    render(<OpenPlanFile onOpened={opened} />);
    const file = new File(['{"format_version":"1.2"}'], 'my plan.json', { type: 'application/json' });
    await userEvent.upload(screen.getByLabelText('Plan file'), file);
    await vi.waitFor(() => expect(opened).toHaveBeenCalledWith(expect.objectContaining({ id: plan.id })));
    expect(requests.at(-1)).toMatchObject({ method: 'POST', url: '/api/v1/external-plans?name=my%20plan.json' });
    expect(requests.at(-1)?.body).toBeInstanceOf(Blob);
  });
  it('shows the server reason when a file is refused', async () => {
    serve(() => Response.json({ error: 'state_not_plan', reason: 'This is a state document, not a plan.' }, { status: 422 }));
    render(<OpenPlanFile onOpened={() => {}} />);
    await userEvent.upload(screen.getByLabelText('Plan file'), new File(['{}'], 'state.json', { type: 'application/json' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('This is a state document, not a plan.');
  });
});
