import type { Operation, OperationEvent } from './types';
import { saveFile } from './lib/download';
import { storageKeys } from './lib/storage';
let token = '';
let csrf = '';
const credential = /^[a-f0-9]{64}$/;
// The session arrives in the URL fragment: the token itself (the printed URL, new tabs) or
// the launch link's one-time nonce, traded once for the token.
export async function initializeSession() {
  const params = new URLSearchParams(window.location.hash.slice(1));
  const incoming = params.get('session');
  const boot = params.get('boot');
  // The credential never enters a request URL, referrer, or state cache.
  window.history.replaceState(null, '', window.location.pathname + window.location.search);
  let fresh = incoming && credential.test(incoming) ? incoming : '';
  if (!fresh && boot && credential.test(boot)) fresh = await exchangeBootstrap(boot);
  try {
    if (fresh) sessionStorage.setItem(storageKeys.session, fresh);
    token = sessionStorage.getItem(storageKeys.session) || '';
  } catch {
    token = fresh;
  }
}
async function exchangeBootstrap(boot: string): Promise<string> {
  try {
    const response = await fetch('/api/v1/session/bootstrap', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ bootstrap: boot }), cache: 'no-store', credentials: 'omit' });
    if (!response.ok) return '';
    const body = await response.json() as { token?: unknown };
    return typeof body.token === 'string' && credential.test(body.token) ? body.token : '';
  } catch {
    return '';
  }
}
const messages: Record<string, string> = {
  operation_running: 'Another operation is already running. Wait for it to finish or cancel it.',
  operation_not_running: 'This operation has already finished.',
  planning_unavailable: 'Planning is not available for this workspace.',
  state_locked: 'Another process holds the state lock, so the state could not be read and nothing ran. Hclaro never unlocks state.',
  workspace_loading: 'Hclaro is still reading the workspace. Try again in a moment.',
  invalid_var_files: 'The selected variable files are no longer available. Reopen the plan dialog and choose again.',
  acknowledgement_required: 'Confirm that this may contact providers and the backend.',
  shutting_down: 'Hclaro is shutting down.',
  log_not_retained: 'The log for this operation is no longer kept. Only the most recent operation logs are retained.',
  invalid_replace: 'The selected instances are no longer in the state snapshot, or include data sources. Reselect managed instances and try again.',
  approval_required: 'Confirm the plan again before applying it.',
  approval_invalid: 'The confirmation expired or was already used. Review the plan and confirm again.',
  confirmation_mismatch: 'The typed confirmation did not match. Nothing was applied.',
  preflight_required: 'Run the preflight checks again before applying.',
  preflight_expired: 'The preflight checks expired. Run them again.',
  preflight_blocked: 'A preflight check now blocks this apply. Nothing was applied.',
  preflight_changed: 'The preflight results changed. Review them again. Nothing was applied.',
  scan_not_found: 'This drift scan is no longer kept. Scan again.',
  scan_not_started: 'The drift scan could not be started.',
  invalid_request: 'The request was refused. Reload the page and try again.',
  // Refusals the server sends without a reason. internal/api/wire_test.go checks that every one has a message.
  ai_failed: 'The assistant could not answer. Nothing was changed.',
  apply_not_started: 'The apply could not be started. Nothing was applied.',
  candidate_not_found: 'This discovered object is no longer in the scan. Scan again.',
  change_not_found: 'This change is no longer available. Reload the page.',
  comparison_not_found: 'This comparison is no longer kept. Compare again.',
  comparison_not_started: 'The comparison could not be started.',
  estimate_not_found: 'This cost estimate is no longer kept. Estimate again.',
  graph_not_found: 'This dependency graph is no longer kept. Generate it again.',
  graph_not_started: 'The dependency graph could not be started.',
  history_not_found: 'This history entry is no longer kept.',
  import_not_started: 'The import plan could not be started. Nothing was imported.',
  removed_not_written: 'The removed blocks could not be written. Nothing was changed.',
  moved_not_written: 'The moved blocks could not be written. Nothing was changed.',
  invalid_cursor: 'The log position is not valid. Reload the page.',
  invalid_filter: 'The history filter is not valid. Clear the filters and try again.',
  invalid_format: 'Choose JSON or Markdown for the export.',
  invalid_limit: 'The page size is not valid. Reload the page.',
  invalid_mode: 'The resource mode filter is not valid. Clear the filters and try again.',
  invalid_offset: 'The page is out of range. Go back to the first page.',
  invalid_profile: 'The execution profile is not valid. Check its fields and try again.',
  invalid_addresses: 'Select at most 200 distinct resources to compare.',
  invalid_group: 'The grouping is not valid. Reload the page.',
  invalid_sort: 'The sort order is not valid. Reload the page.',
  invalid_status: 'The status filter is not valid. Clear the filters and try again.',
  match_not_found: 'This compared resource is no longer in the comparison. Reload it.',
  node_not_found: 'This node is not in the dependency graph.',
  operation_not_found: 'This operation is no longer kept.',
  package_failed: 'The context package could not be built. Nothing was shared.',
  plan_not_found: 'This plan is no longer kept. Run a new plan, or open the file again.',
  plan_not_started: 'The plan could not be started.',
  resource_not_found: 'This resource is no longer in the state snapshot. Read the workspace again.',
  route_not_found: 'This feature is not available in this session.',
  snapshot_unavailable: 'The workspace state is not readable yet. Read the workspace again.'
};
export class ApiError extends Error {
  // fields are the structural paths of a blocked AI context package, never values.
  constructor(public code: string, message: string, public fields: string[] = []) {
    super(message);
  }
}
// Server-side refusals, including the request guard's, carry a code and a specific reason.
async function failure(response: Response): Promise<ApiError> {
  if (response.status === 401) return new ApiError('unauthorized', 'This session is locked. Open the private URL printed by the running Hclaro CLI.');
  let code = '';
  let reason = '';
  let fields: string[] = [];
  try {
    const body = await response.json() as { error?: string; reason?: string; blockedFields?: unknown };
    code = body.error || '';
    reason = body.reason || '';
    if (Array.isArray(body.blockedFields)) fields = body.blockedFields.filter((f): f is string => typeof f === 'string');
  } catch {/* Non-JSON errors use the generic message. */}
  return new ApiError(code, reason || messages[code] || 'Unable to reach the local Hclaro server. Check that it is still running, then retry.', fields);
}
// Limits the server enforces and the UI quotes; served by /session so the UI keeps no copy.
export type Limits = { maxReplace: number; operations: number; operationLogs: number; driftScans: number; driftMaxAgeHours: number; graphs: number; graphMaxAgeHours: number; graphMaxMebibytes: number; graphMaxNodes: number; graphMaxEdges: number };
type Session = { csrfToken: string; version?: string; capabilities?: { scopedExecution?: boolean }; limits?: Limits };
// The one /session read: it serves the capabilities query and the CSRF header of mutations.
// Concurrent callers share the request in flight; nothing is kept after it settles.
let pendingSession: Promise<Session> | undefined;
function fetchSession(): Promise<Session> {
  pendingSession ??= request<Session>('GET', 'session').then(session => {
    csrf = session.csrfToken;
    return session;
  }).finally(() => { pendingSession = undefined; });
  return pendingSession;
}
export const sessionQuery = { queryKey: ['session'], queryFn: fetchSession, staleTime: Infinity };
// Every API call goes through here and throws only ApiError for a refusal. Mutating requests
// carry the per-launch CSRF token in a header (the server also checks Origin); a CSRF refusal
// refetches the token and retries once, since the guard ran no handler.
async function request<T>(method: 'GET' | 'POST' | 'PATCH' | 'DELETE', path: string, body?: unknown, retried = false): Promise<T> {
  const headers: Record<string, string> = { Authorization: `Bearer ${token}` };
  if (method !== 'GET') {
    if (!csrf) await fetchSession();
    headers['Content-Type'] = 'application/json';
    headers['X-Hclaro-CSRF'] = csrf;
  }
  const response = await fetch(`/api/v1/${path}`, { method, headers, body: method === 'GET' ? undefined : body instanceof Blob ? body : JSON.stringify(body), cache: 'no-store' });
  if (response.ok) return response.json() as Promise<T>;
  const error = await failure(response);
  if (error.code === 'csrf_invalid' && !retried) {
    await fetchSession();
    return request<T>(method, path, body, true);
  }
  throw error;
}
export function api<T>(path: string): Promise<T> {
  return request<T>('GET', path);
}
export function send<T>(method: 'POST' | 'PATCH' | 'DELETE', path: string, body: unknown): Promise<T> {
  return request<T>(method, path, body);
}
// upload posts a chosen file as the raw JSON request body (a plan made elsewhere, M36-03).
export function upload<T>(path: string, file: Blob): Promise<T> {
  return request<T>('POST', path, file);
}
// A new browser tab has its own sessionStorage, so the session travels in the URL fragment,
// which is never sent to the server and is removed from history on arrival.
export function openInNewTab(path: string) {
  window.open(`${path}#session=${token}`, '_blank', 'noopener');
}
type StreamHandlers = {
  log: (event: OperationEvent) => void;
  status: (operation: Operation) => void;
  truncated: () => void;
};
// Server-sent events are read with fetch so the session token stays in a header, never a URL.
// Resolves true when the server reports the end of the operation. path is the operation's
// route, for example "operations/<id>" or a Hub workspace's "contexts/<cid>/operations/<id>".
export async function streamEvents(path: string, after: number, handlers: StreamHandlers, signal: AbortSignal): Promise<boolean> {
  const response = await fetch(`/api/v1/${path}/events?after=${after}`, {
    headers: {
      Authorization: `Bearer ${token}`,
      Accept: 'text/event-stream'
    },
    cache: 'no-store',
    signal
  });
  if (!response.ok) throw await failure(response);
  if (!response.body) return false;
  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  let ended = false;
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    let boundary;
    while ((boundary = buffer.indexOf('\n\n')) >= 0) {
      const block = buffer.slice(0, boundary);
      buffer = buffer.slice(boundary + 2);
      let event = 'message';
      let data = '';
      for (const line of block.split('\n')) {
        if (line.startsWith('event: ')) event = line.slice(7);
        else if (line.startsWith('data: ')) data += line.slice(6);
      }
      if (!data) continue;
      const payload = JSON.parse(data);
      if (event === 'log') handlers.log(payload as OperationEvent);
      else if (event === 'status') handlers.status(payload as Operation);
      else if (event === 'truncated') handlers.truncated();
      else if (event === 'end') ended = true;
    }
  }
  return ended;
}
// download saves an authenticated GET response as a file. The bearer token stays in a header;
// the browser receives only a local object URL.
export async function download(path: string, filename: string) {
  const response = await fetch(`/api/v1/${path}`, {
    headers: {
      Authorization: `Bearer ${token}`
    },
    cache: 'no-store'
  });
  if (!response.ok) throw await failure(response);
  saveFile(await response.blob(), filename);
}
