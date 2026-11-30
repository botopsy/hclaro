import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import type { Resource } from '../types';
import { Inspector, ResourceTable } from './Explorer';

const row = (id: string, keyAttributes?: string) => ({ id, address: `aws_s3_bucket.${id}`, mode: 'managed', type: 'aws_s3_bucket', name: id, provider: 'aws', module: '', attributes: null, keyAttributes }) as Resource;

function table(resources: Resource[], groupBy: 'none' | 'type' = 'none', groupCounts?: { key: string; count: number }[]) {
  render(<ResourceTable resources={resources} groupCounts={groupCounts} groupBy={groupBy} showProvider={false} drift={() => ({ label: 'Not checked', tone: 'neutral' })} selected={new Set()} onSelectedChange={() => {}} onOpen={() => {}} density="comfortable" />);
}

describe('Key attributes column', () => {
  it('shows the summary with a full-text tooltip', () => {
    table([row('a', 'logs-bucket')]);
    expect(screen.getByText('Key attributes')).toBeTruthy();
    expect(screen.getByTitle('logs-bucket')).toBeTruthy();
  });
  it('is hidden when no row has a summary', () => {
    table([row('a')]);
    expect(screen.queryByText('Key attributes')).toBeNull();
  });
});

describe('Group headers', () => {
  it('show the server count over all pages, not the rows on this page', () => {
    table([row('a'), row('b')], 'type', [{ key: 'aws_s3_bucket', count: 70 }]);
    expect(screen.getByText('70')).toBeTruthy();
    expect(screen.queryByText('2')).toBeNull();
  });
});

describe('Inspector console link', () => {
  const base = { id: 'r1', address: 'aws_s3_bucket.b', mode: 'managed', type: 'aws_s3_bucket', name: 'b', provider: 'registry.terraform.io/hashicorp/aws', module: '', attributes: {} } as const;
  const show = (resource: Resource) => render(<QueryClientProvider client={new QueryClient()}><Inspector resource={resource} loading={false} close={() => {}} copy={async () => {}} editor="vscode" notify={() => {}} drift={{ label: 'Not checked', tone: 'neutral' }} /></QueryClientProvider>);
  it('opens the server-built URL in a new tab without opener access', () => {
    show({ ...base, console: { url: 'https://console.aws.amazon.com/s3/buckets/b?region=eu-west-1', cloud: 'aws' } });
    const link = screen.getByRole('link', { name: /Open in AWS Console/ });
    expect(link).toHaveAttribute('href', 'https://console.aws.amazon.com/s3/buckets/b?region=eu-west-1');
    expect(link).toHaveAttribute('target', '_blank');
    expect(link).toHaveAttribute('rel', 'noopener noreferrer');
  });
  it('words the link for Google Cloud and Azure', () => {
    show({ ...base, console: { url: 'https://portal.azure.com/#@/resource/subscriptions/x', cloud: 'azure' } });
    expect(screen.getByRole('link', { name: /Open in Azure Portal/ })).toHaveAttribute('href', 'https://portal.azure.com/#@/resource/subscriptions/x');
    cleanup();
    show({ ...base, console: { url: 'https://console.cloud.google.com/storage/browser/b?project=p', cloud: 'gcp' } });
    expect(screen.getByRole('link', { name: /Open in Google Cloud Console/ })).toBeInTheDocument();
  });
  it('shows no link when the server returned none', () => {
    show({ ...base });
    expect(screen.queryByRole('link', { name: /AWS Console/ })).toBeNull();
  });
});
