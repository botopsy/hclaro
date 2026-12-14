import type { ContextInfo } from './hub';
export type ConsoleLink = { url: string; cloud: 'aws' | 'gcp' | 'azure'; generic?: boolean };
export type Resource = {
  id: string;
  address: string;
  mode: 'managed' | 'data';
  type: string;
  name: string;
  provider: string;
  module: string;
  index?: unknown;
  attributes: unknown;
  keyAttributes?: string;
  // "Open in AWS Console" (M36-05): built by the server only when asked; generic is the ARN-only fallback.
  console?: ConsoleLink;
};
export type Module = {
  address: string;
  parent: string;
  count: number;
};
export type Workspace = {
  status: 'loading' | 'ready' | 'empty' | 'error';
  capturedAt?: string;
  diagnostic?: {
    code: string;
    message: string;
  };
  info: {
    project: string;
    engine: string;
    version: string;
    workspace: string;
    backend: string;
    executionMode: string;
    initialized: boolean;
    providerLock: boolean;
    locks?: Record<string, { version: string; constraints?: string }>;
    lockError?: boolean;
    warnings: string[];
    capabilities: {
      canReadState: boolean;
      canPlan: boolean;
      planReason?: string;
      canApplySavedPlan: boolean;
      applyReason?: string;
      supportsImportBlocks: boolean;
      supportsGeneratedConfig: boolean;
      canImport: boolean;
      importReason?: string;
      supportsRemovedBlocks: boolean;
    };
  };
  context?: ContextInfo;
  managed: number;
  data: number;
  modules: Module[];
  providers: Record<string, number>;
  types: Record<string, number>;
};
export type ResourcePage = {
  resources: Resource[];
  total: number;
  groups?: { key: string; count: number }[];
};
