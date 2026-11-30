import { useQuery } from '@tanstack/react-query';
import { ExternalLink } from 'lucide-react';
import { api } from '../api';
import { Button } from './ui/button';
import { readJSON, storageKeys } from '../lib/storage';
import { scopeKey, scopedPath, type PlanScope } from '../lib/scope';
import type { ConsoleLink as Link, Resource } from '../types';

// Whether Settings › Console links is on (on unless explicitly turned off); read where React state is not shared.
export const consoleLinksOn = () => (readJSON('local', storageKeys.preferences) as { consoleLinks?: unknown } | null)?.consoleLinks !== false;

// The server builds the URL; the browser only renders it.
const clouds = { aws: ['AWS Console', 'AWS'], gcp: ['Google Cloud Console', 'Google Cloud'], azure: ['Azure Portal', 'Azure'] } as const;
export function ConsoleAnchor({ link }: { link: Link }) {
  const [label, name] = clouds[link.cloud] ?? clouds.aws;
  return <Button asChild variant="outline" size="small"><a className="console-link" href={link.url} target="_blank" rel="noopener noreferrer" title={`Opens ${name} in your browser. The resource ID and its project, region or subscription are in the link.`}><ExternalLink size={12} aria-hidden="true" />Open in {label}{link.generic ? ' (generic)' : ''}</a></Button>;
}

// For a recorded resource id (the graph panel): the same detail request, and cache entry, as the inspector's.
export function ResourceConsoleLink({ scope, resourceId }: { scope: PlanScope; resourceId: string }) {
  const on = consoleLinksOn();
  const detail = useQuery({
    queryKey: ['resource', scopeKey(scope), resourceId, on],
    queryFn: () => api<Resource>(scopedPath(scope, `resources/${resourceId}`) + (on ? '?console=1' : '')),
    enabled: on
  });
  return detail.data?.console ? <ConsoleAnchor link={detail.data.console} /> : null;
}
