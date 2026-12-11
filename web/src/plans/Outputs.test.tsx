import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it, vi } from 'vitest';
import plan from '../../../fixtures/plan/all-actions.golden.json';
import type { Plan } from '../types';
import { PlanReview } from './PlanReview';

afterEach(() => vi.unstubAllGlobals());

const cid = 'c'.repeat(32);

it('reads output values only on click, through the launch project’s Hub entry', async () => {
  const outputs = [{ name: 'url', actions: ['no-op'], action: 'no-op', before: null, after: null }, { name: 'token', actions: ['no-op'], action: 'no-op', before: null, after: null, sensitive: true }];
  const calls: string[] = [];
  vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input);
    calls.push(url);
    if (url.endsWith('projects')) return Response.json({ projects: [{ id: 'p1', launch: true }] });
    if (url.endsWith('contexts')) return Response.json({ id: cid });
    if (url.endsWith('outputs/values')) return Response.json({ outputs: [{ name: 'url', type: 'string', sensitive: false, hidden: false, value: 'registry.example' }, { name: 'token', type: 'string', sensitive: true, hidden: true }], unlisted: 0 });
    if (url.endsWith('outputs/token/reveal')) return Response.json({ value: 'synthetic-value' });
    return Response.json({});
  }));
  const user = userEvent.setup();
  render(<QueryClientProvider client={new QueryClient()}><PlanReview plan={{ ...plan, outputs, id: 'a'.repeat(32), createdAt: '2026-11-05T09:00:00Z', engine: 'terraform', workspace: 'demo', varFiles: [], replace: [], kind: 'plan', artifactSha256: 'c'.repeat(64), apply: { available: false, artifactRetained: false } } as unknown as Plan} copy={async () => {}} /></QueryClientProvider>);
  await user.click(screen.getByRole('tab', { name: /Outputs/ }));
  expect(calls.some(u => u.includes('outputs'))).toBe(false);
  await user.click(screen.getByRole('button', { name: 'Show values' }));
  expect(await screen.findByText('registry.example')).toBeInTheDocument();
  expect(screen.queryByText('synthetic-value')).not.toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Reveal token' }));
  expect(await screen.findByText('synthetic-value')).toBeInTheDocument();
  expect(calls.some(u => u.endsWith(`contexts/${cid}/outputs/values`))).toBe(true);
});
