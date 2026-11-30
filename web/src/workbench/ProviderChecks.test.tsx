import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ProvidersView } from './Directory';
import { SettingsPanel } from './SettingsPanel';

const aws = 'registry.terraform.io/hashicorp/aws';
let state = { available: true, enabled: true };
let calls: { method: string; url: string; body?: unknown }[] = [];

beforeEach(() => {
  state = { available: true, enabled: true };
  calls = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    if (init?.method && init.method !== 'GET') calls.push({ method: init.method, url, body: init.body ? JSON.parse(String(init.body)) : undefined });
    if (url.endsWith('/session')) return Response.json({ csrfToken: 'e'.repeat(64), version: '0.1.0' });
    if (url.endsWith('/provider-checks/run')) return Response.json({ results: [{ source: aws, latest: '5.40.0' }] });
    if (url.endsWith('/provider-checks/setting')) { state = { available: true, enabled: JSON.parse(String(init?.body)).enabled }; return Response.json(state); }
    if (url.endsWith('/provider-checks')) return Response.json(state);
    if (url.endsWith('/ai/settings')) return Response.json({ enabled: false, providers: [] });
    return Response.json({ error: 'route_not_found' }, { status: 404 });
  }));
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

const wrap = (ui: React.ReactNode) => render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>);
const view = () => wrap(<ProvidersView engine="terraform" providers={{ [aws]: 3 }} lockfile locks={{ [aws]: { version: '5.31.0' } }} open={vi.fn()} />);

describe('Provider version checks', () => {
  it('makes no request until Check for updates is clicked on a provider, then shows how far behind', async () => {
    view();
    const button = await screen.findByRole('button', { name: 'Check aws for updates' });
    expect(calls).toEqual([]);
    await userEvent.setup().click(button);
    expect(await screen.findByText('9 minor versions behind', { exact: false })).toBeInTheDocument();
    expect(calls).toEqual([{ method: 'POST', url: expect.stringContaining('/provider-checks/run'), body: { engine: 'terraform', sources: [aws] } }]);
  });
  it('shows no note and no button when off', async () => {
    state.enabled = false;
    view();
    await screen.findByText('5.31.0');
    expect(screen.queryByText(/Provider version checks/)).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Check aws for updates' })).not.toBeInTheDocument();
  });
  it('shows nothing about checks when unavailable (strict local-only)', async () => {
    state = { available: false, enabled: false };
    view();
    await screen.findByText('5.31.0');
    expect(screen.queryByText(/Provider version checks/)).not.toBeInTheDocument();
    wrap(<SettingsPanel preferences={{ theme: 'system', density: 'comfortable', grouping: 'module', editor: 'vscode', sidebar: 'expanded', consoleLinks: true }} changePreference={vi.fn()} />);
    await userEvent.setup().click(screen.getByRole('tab', { name: 'Network' }));
    await screen.findByText('Console links');
    expect(screen.queryByRole('group', { name: 'Provider version checks' })).not.toBeInTheDocument();
  });
  it('the Settings switch saves the choice', async () => {
    state.enabled = false;
    wrap(<SettingsPanel preferences={{ theme: 'system', density: 'comfortable', grouping: 'module', editor: 'vscode', sidebar: 'expanded', consoleLinks: true }} changePreference={vi.fn()} />);
    await userEvent.setup().click(screen.getByRole('tab', { name: 'Network' }));
    const group = await screen.findByRole('group', { name: 'Provider version checks' });
    await userEvent.setup().click(group.querySelector('button:first-child')!);
    await waitFor(() => expect(calls).toEqual([{ method: 'POST', url: expect.stringContaining('/provider-checks/setting'), body: { enabled: true } }]));
  });
});
