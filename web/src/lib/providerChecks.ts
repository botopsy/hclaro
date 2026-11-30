import { queryOptions } from '@tanstack/react-query';
import { api } from '../api';

// Provider version checks are opt-in (Settings) and run only from a click on the Providers page.
export type ProviderChecksState = { available: boolean; enabled: boolean };
export type ProviderCheck = { source: string; latest?: string; skipped?: string; error?: string };

export const providerChecksQuery = queryOptions({ queryKey: ['provider-checks'], queryFn: () => api<ProviderChecksState>('provider-checks'), retry: false });
