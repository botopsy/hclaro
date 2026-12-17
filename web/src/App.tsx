import { useEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { ArrowLeft, ArrowRight, Box, GitCompareArrows, RefreshCcw, Check, Layers3, LoaderCircle, Menu, Search, Unlink, X } from 'lucide-react';
import { ApiError, api, openInNewTab, send } from './api';
import type { DriftScan, ReplaceTarget, Resource, ResourcePage } from './types';
import { contextPath, isExplorerView, navigate, parseRoute, productionLike, projectPath, takeLinkedResource, useRoute, workbenchKey, type Route } from './router';
import { AddProjectDialog, HubView, ProjectView } from './hub/HubView';
import { Button } from './components/ui/button';
import { PlansView } from './plans/PlansView';
import { RemovedDialog, removedMaxSelection, removedUnsupported } from './plans/Removed';
import { OperationsView } from './plans/OperationsView';
import { scopeKey, scopedPath } from './lib/scope';
import { activeOperation, revealValue, useLimits } from './lib/queries';
import { ImportView } from './imports/ImportView';
import { DriftView } from './drift/DriftView';
import { DiscoveryView } from './discovery/DiscoveryView';
import { GraphView } from './graph/GraphView';
import { CompareView, prefillCompare } from './compare/CompareView';
import { HistoryView } from './history/HistoryView';
import { ExternalPlanPage } from './plans/ExternalPlan';
import { ToolsView } from './hub/ToolsView';
import { LaunchTools } from './hub/LaunchTools';
import { ContextSelector } from './profiles/ContextSelector';
import { GitView, gitPrefix } from './git/GitView';
import { globalPages, importDiscoveryTabs, navItem, onProjectPage, pageOf, type NavContext, type NavItem, type NavMode, type View } from './navigation/config';
import { ImportDiscoveryTabs, Sidebar } from './navigation/Sidebar';
import { ProjectSwitcher, switchTargets, type CurrentProject } from './navigation/ProjectSwitcher';
import { ConfirmSwitch } from './navigation/ConfirmSwitch';
import { WorkspaceSwitcher } from './navigation/WorkspaceSwitcher';
import { WorkspaceDialog } from './hub/WorkspaceDialog';
import { CommandPalette } from './navigation/CommandPalette';
import { WarningChips } from './navigation/WarningChips';
import type { DiscoveryPrefill } from './types';
import { useWorkbenchContext } from './workbench/useWorkbenchContext';
import { useMedia, usePreferences } from './workbench/preferences';
import { ErrorState } from './components/ErrorState';
import { Inspector, ResourceTable, driftOf, targetFlags, type GroupBy } from './workbench/Explorer';
import { Segmented } from './components/Segmented';
import { EmptyState } from './components/EmptyState';
import { Overview } from './workbench/Overview';
import { SettingsPanel } from './workbench/SettingsPanel';
import { PageHeader } from './components/PageHeader';
import { useAssistEnabled } from './assist/AskAI';
import { AssistantPage } from './assist/AssistantPage';
import { providerName } from './lib/format';
import { ModulesGrid, ProvidersView } from './workbench/Directory';
import { ProductionBadge } from './components/ProductionBadge';
import { UpdateNotice } from './components/UpdateNotice';
import { errorMessage } from './lib/errorMessage';
import { useDebounced } from './lib/useDebounced';
// Each project workspace gets its own Workbench instance (keyed below), so filters,
// selections and cached queries can never carry over from another context.
export default function App() {
  const route = useRoute();
  return <Workbench key={workbenchKey(route)} route={route} />;
}
const isImportTab = (view: View) => importDiscoveryTabs.some(t => t.view === view);
const diagnosticTitles: Record<string, string> = {
  uninitialized: 'Initialize this workspace first',
  missing_cli: 'An IaC engine is needed',
  state_locked: 'Another process holds the state lock',
  aws_vault_read_deferred: 'Read with aws-vault when you are ready'
};
// Below this width the sidebar is a dismissible drawer instead of a column.
const narrowQuery = '(width <= 900px)';
function Workbench({
  route
}: {
  route: Route;
}) {
  const scoped = route.kind === 'context' ? route : undefined;
  // Hub, comparison and history pages have no workspace of their own.
  const onHub = !onProjectPage(route);
  const comparing = route.kind === 'compare';
  const historyPage = route.kind === 'history';
  const [localView, setViewState] = useState<View>(scoped ? scoped.view : 'Resources');
  // In a Hub workspace the URL holds the explorer view, so back and forward work.
  const view: View = scoped && localView !== 'Settings' ? scoped.view : localView;
  // Back and forward between explorer views of a Hub workspace also leave Settings.
  const routedView = scoped?.view;
  const [seenView, setSeenView] = useState(routedView);
  if (routedView !== seenView) {
    setSeenView(routedView);
    if (routedView) setViewState(routedView);
  }
  // The Import & discovery entry reopens the workflow last used in this tab.
  const [importTab, setImportTab] = useState<View>('Import');
  // Narrow screens: the sidebar is a drawer, closed until opened from the top bar.
  const narrow = useMedia(narrowQuery);
  const [drawerRequested, setNavOpen] = useState(false);
  const navOpen = drawerRequested && narrow;
  const menuButton = useRef<HTMLButtonElement>(null);
  // A project or workspace switch waiting for confirmation (it would discard work in this tab).
  const [pendingSwitch, setPendingSwitch] = useState<string>();
  const [addingProject, setAddingProject] = useState(false);
  // The name typed in the workspace switcher; the reviewed, confirmed create dialog is open.
  const [creatingWorkspace, setCreatingWorkspace] = useState<string>();
  const [paletteOpen, setPaletteOpen] = useState(false);
  const { preferences, changePreference } = usePreferences();
  // Icon-only mode is a desktop preference; the narrow-screen drawer always shows labels.
  const compact = preferences.sidebar === 'compact' && !narrow;
  const [search, setSearch] = useState('');
  const [module, setModule] = useState<string | undefined>();
  const [provider, setProvider] = useState('');
  const [type, setType] = useState('');
  const [mode, setMode] = useState('');
  const [sort, setSort] = useState<'asc' | 'desc'>('asc');
  const [page, setPage] = useState(0);
  // Clearing the search (Reset, choosing a type or provider) applies at once; typing is debounced.
  const debounced = useDebounced(search, 180);
  const query = search ? debounced : '';
  // A new search starts at the first page.
  const [pagedQuery, setPagedQuery] = useState(query);
  if (pagedQuery !== query) {
    setPagedQuery(query);
    setPage(0);
  }
  // A deep link (for example from a comparison) may name the resource to inspect.
  const [selected, setSelected] = useState<string | undefined>(() => scoped ? takeLinkedResource() : undefined);
  const [groupBy, setGroupByRaw] = useState<GroupBy>(() => preferences.grouping === 'flat' ? 'none' : preferences.grouping);
  // Pages are ordered by group, so a new grouping starts at the first page.
  const setGroupBy = (value: GroupBy) => { setGroupByRaw(value); setPage(0); };
  const [notice, setNotice] = useState('');
  // The toast clears itself; setting a new notice restarts the timer.
  useEffect(() => {
    if (!notice) return;
    const timer = setTimeout(() => setNotice(''), 5000);
    return () => clearTimeout(timer);
  }, [notice]);
  const [planId, setPlanId] = useState<string>();
  // Rows checked in Resources, kept across pages and filters. Only the managed ones can be
  // planned for replacement.
  const [selection, setSelection] = useState<ReadonlyMap<string, Resource>>(new Map());
  const [pendingReplace, setPendingReplace] = useState<ReplaceTarget[]>();
  const [removing, setRemoving] = useState<string[]>();
  // Set when Drift asks for a separate normal plan: Plans opens its preflight once.
  const [planRequested, setPlanRequested] = useState(false);
  // Set by "Inspect impact" in a replace plan: Graph overlays that plan and selects the address.
  const [graphFocus, setGraphFocus] = useState<{ planId: string; address: string }>();
  // Set by "Prepare import" in Cloud discovery: the import wizard opens with it.
  const [importPrefill, setImportPrefill] = useState<DiscoveryPrefill>();
  const searchRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLElement>(null);
  // A Hub workspace is opened explicitly (it runs CLI reads); "Read again" opens a fresh one.
  const [generation, setGeneration] = useState(0);
  const { projects, project, launchProject, profileProject, profile, opened, readScope, workspace, session, hubExecution, planScope, operations } = useWorkbenchContext(route, generation);
  const w = workspace.data;
  const noLaunch = !scoped && w?.diagnostic?.code === 'no_launch_project';
  // Resource IDs are derived from addresses, so they also match the same address in another
  // context of this workspace (another profile): a replacement selection never outlives its context.
  const contextId = opened.data?.id;
  const [selectionContext, setSelectionContext] = useState(contextId);
  if (selectionContext !== contextId) {
    setSelectionContext(contextId);
    setSelection(new Map());
    setPendingReplace(undefined);
    setRemoving(undefined);
  }
  // Git routes of this tab's project: the launch project's at the API root, a Hub project's by ID.
  const gitBase = scoped ? gitPrefix(scoped.projectId) : w && !noLaunch ? '' : undefined;
  const closed = workspace.error instanceof ApiError && workspace.error.code === 'context_closed';
  // Navigation context: which project the sidebar shows and what its items may open.
  const pageProject = route.kind === 'project' ? projects.data?.projects?.find(p => p.id === route.projectId) : undefined;
  const pageProjectWorkspace = pageProject?.status === 'ready' ? pageProject.lastWorkspace || pageProject.inspection?.cliDefault : undefined;
  const navMode: NavMode = scoped ? 'hub-workspace' : route.kind === 'project' ? 'hub-project' : noLaunch ? 'none' : 'launch';
  const aiEnabled = useAssistEnabled();
  const navContext: NavContext = { route, mode: navMode, view, projectWorkspace: pageProjectWorkspace, scopedExecution: hubExecution, ai: aiEnabled };
  const currentProject: CurrentProject = scoped ? project ? { name: project.alias, detail: 'Hub project', status: 'ready' } : projects.isPending ? { name: opened.data?.alias || 'Hub project', detail: 'Loading…', status: 'loading' } : { name: opened.data?.alias || 'Unknown project', detail: 'Not found in the Hub', status: 'missing' } : route.kind === 'project' ? pageProject ? { name: pageProject.alias, detail: 'Choose a workspace', status: 'ready' } : projects.isPending ? { name: 'Hub project', detail: 'Loading…', status: 'loading' } : { name: 'Unknown project', detail: 'Not found in the Hub', status: 'missing' } : noLaunch ? { name: 'No project open', detail: 'Choose one in Projects', status: 'none' } : w ? { name: w.info.project || 'Local workspace', detail: 'Opened from terminal', status: 'ready' } : { name: 'Local workspace', detail: 'Opened from terminal', status: workspace.isPending ? 'loading' : 'ready' };
  const registry = projects.data?.projects || [];
  const launchRoot = projects.data?.launchRoot;
  const currentHubId = scoped?.projectId || (route.kind === 'project' ? route.projectId : undefined);
  const targets = switchTargets(registry, launchRoot, { launch: route.kind === 'launch' && !noLaunch, hubId: currentHubId });
  // Work kept only in this tab's workbench, lost when another workbench takes over the tab.
  const unsaved = [
    ...(selection.size ? [`${selection.size} resource${selection.size === 1 ? '' : 's'} selected`] : []),
    ...(pendingReplace ? ['A replacement plan that was not started'] : []),
    ...(importPrefill ? ['An import prepared from cloud discovery'] : [])
  ];
  function requestSwitch(path: string) {
    setNavOpen(false);
    if (unsaved.length && workbenchKey(parseRoute(path)) !== workbenchKey(route)) setPendingSwitch(path);
    else navigate(path);
  }
  function go(item: NavItem) {
    setNavOpen(false);
    const target = item.target;
    if (target.kind === 'route') {
      navigate(globalPages[target.route].path);
      return;
    }
    const next = item.id === 'import-discovery' ? importTab : target.view;
    // A Hub project page opens the chosen view in the workspace last used there.
    if (route.kind === 'project' && next !== 'Settings' && pageProjectWorkspace) {
      requestSwitch(contextPath(route.projectId, pageProjectWorkspace, isExplorerView(next) ? next : 'Resources'));
      return;
    }
    setView(next);
  }
  useEffect(() => {
    if (!navOpen) return;
    document.querySelector<HTMLElement>('#app-sidebar .sidebar-close')?.focus();
    function key(event: globalThis.KeyboardEvent) {
      if (event.key !== 'Escape' || event.defaultPrevented) return;
      setNavOpen(false);
      menuButton.current?.focus();
    }
    window.addEventListener('keydown', key);
    return () => window.removeEventListener('keydown', key);
  }, [navOpen]);
  function setView(next: View) {
    setViewState(next);
    if (next !== 'Plans') setPlanRequested(false);
    if (isImportTab(next)) setImportTab(next);
    if (scoped && isExplorerView(next)) navigate(contextPath(scoped.projectId, scoped.workspace, next));
    else if (onHub) navigate('/');
  }
  useEffect(() => {
    // Started from the Hub, there is no launch project to show: go to the Hub instead.
    if (noLaunch && route.kind === 'launch' && view !== 'Settings') navigate(globalPages.hub.path, true);
  }, [noLaunch, route.kind, view]);
  const reread = () => setGeneration(g => g + 1);
  // Project tools run in a Hub workspace context. For the project opened from the terminal,
  // Tools opens its Hub entry in the workspace this view reads; unsaved projects go to the
  // Hub, which offers Save to Hub.
  const launchToolsWorkspace = w?.info.workspace || launchProject?.inspection?.cliDefault || 'default';
  function openLaunchTools() {
    if (launchProject) {
      requestSwitch(contextPath(launchProject.id, launchToolsWorkspace, 'Tools'));
      return;
    }
    setNotice('Save this project to the Hub to run project tools: use Save to Hub below.');
    navigate(globalPages.hub.path);
  }
  // The project opened from the terminal is inspected and read again on the server, as at
  // startup, for example after it was initialized from the Hub. No init, plan or refresh runs.
  const [rereading, setRereading] = useState(false);
  async function rereadLaunch() {
    setRereading(true);
    try {
      await send('POST', 'workspace/reload', {});
      await workspace.refetch();
    } catch (e) {
      setNotice(errorMessage(e, 'Unable to read the project again.'));
    } finally {
      setRereading(false);
    }
  }
  const runningOperation = activeOperation(operations.data?.operations);
  // Configuration constraints per provider from this context's latest finished Tools > Providers run.
  const requiredProviders = (() => {
    const run = operations.data?.operations?.find(o => o.tool?.tool === 'providers' && o.tool.contextId === contextId && o.tool.outcome !== 'not_checked' && o.tool.providers);
    const out: Record<string, string[]> = {};
    for (const r of run?.tool?.providers?.configuration ?? []) if (r.constraint) (out[r.source] ??= []).push(r.constraint);
    return out;
  })();
  const ready = w?.status === 'ready' || w?.status === 'empty';
  const parameters = new URLSearchParams({
    query,
    provider,
    type,
    mode,
    sort,
    offset: String(page * 50),
    limit: '50'
  });
  if (module !== undefined) parameters.set('module', module);
  if (groupBy !== 'none') parameters.set('group', groupBy);
  const resources = useQuery({
    queryKey: ['resources', readScope ? scopeKey(readScope) : 'none', parameters.toString()],
    queryFn: () => api<ResourcePage>(scopedPath(readScope!, `resources?${parameters}`)),
    enabled: ready && !!readScope
  });
  const detail = useQuery({
    queryKey: ['resource', readScope ? scopeKey(readScope) : 'none', selected, preferences.consoleLinks],
    queryFn: () => api<Resource>(scopedPath(readScope!, `resources/${selected}`) + (preferences.consoleLinks ? '?console=1' : '')),
    enabled: !!selected && !!readScope
  });
  // The DRIFT column and Overview: the latest scan of this workspace, shared with Drift detection's cache.
  const driftScans = useQuery({
    queryKey: ['drift-scans', planScope ? scopeKey(planScope) : 'none', w?.status],
    queryFn: () => api<{ scans: DriftScan[] }>(scopedPath(planScope!, 'drift-scans')),
    enabled: ready && !!planScope && (view === 'Resources' || view === 'Overview')
  });
  const drift = (id: string) => driftOf(driftScans.data?.scans, id);
  useEffect(() => {
    function keyboard(event: globalThis.KeyboardEvent) {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault();
        // Never on top of another dialog: its focus trap and checks stay in charge.
        if (!document.querySelector('[aria-modal="true"]')) setPaletteOpen(true);
      }
      if (event.key === 'Escape' && !onHub) {
        setSelected(undefined);
        setNotice('');
      }
    }
    window.addEventListener('keydown', keyboard);
    return () => window.removeEventListener('keydown', keyboard);
  }, [onHub]);
  useEffect(() => {
    if (listRef.current) listRef.current.scrollTop = 0;
  }, [page, query, provider, type, mode, module, sort]);
  function chooseModule(value: string | undefined) {
    setModule(value);
    setPage(0);
    setView('Resources');
  }
  function resetFilters() {
    setSearch('');
    setModule(undefined);
    setProvider('');
    setType('');
    setMode('');
    setPage(0);
  }
  async function copy(value: string, label: string) {
    try {
      await navigator.clipboard.writeText(value);
      setNotice(`${label} copied`);
    } catch {
      setNotice('Clipboard is unavailable. Select and copy the text manually.');
    }
  }
  const total = w ? w.managed + w.data : 0;
  const maxReplace = useLimits()?.maxReplace;
  const checked = Array.from(selection.values());
  const replaceTargets: ReplaceTarget[] = checked.filter(r => r.mode === 'managed').map(r => ({ id: r.id, address: r.address }));
  const replaceBlocked = !w?.info.capabilities.canPlan ? w?.info.capabilities.planReason || 'Plans are unavailable for this workspace.' : runningOperation ? 'A command is running for this project.' : !replaceTargets.length ? 'Only managed instances can be replaced; data sources cannot.' : maxReplace !== undefined && replaceTargets.length > maxReplace ? `Select at most ${maxReplace} managed instances to replace.` : undefined;
  const removeTargets = checked.filter(r => r.mode === 'managed').map(r => r.address);
  const removeBlocked = !w?.info.capabilities.canPlan ? w?.info.capabilities.planReason || 'Plans are unavailable for this workspace.' : !w.info.capabilities.supportsRemovedBlocks ? removedUnsupported : runningOperation ? 'A command is running for this project.' : !removeTargets.length ? 'Only managed instances can be forgotten; data sources cannot.' : removeTargets.length > removedMaxSelection ? `Select at most ${removedMaxSelection} managed instances.` : undefined;
  const moduleStopBlocked = !w?.info.capabilities.canPlan ? w?.info.capabilities.planReason || 'Plans are unavailable for this workspace.' : !w.info.capabilities.supportsRemovedBlocks ? removedUnsupported : runningOperation ? 'A command is running for this project.' : undefined;
  function choose(keys: Set<string>) {
    const rows = resources.data?.resources ?? [];
    setSelection(current => new Map(Array.from(keys, k => [k, current.get(k) ?? rows.find(r => r.id === k)] as const).filter((e): e is [string, Resource] => !!e[1])));
  }
  const browsing = view === 'Resources' && !onHub && ready && !w?.diagnostic;
  const filtered = !!(query || module !== undefined || provider || type || mode);
  const workspaceControl = scoped ? <WorkspaceSwitcher project={project?.alias || opened.data?.alias || 'this project'} workspace={scoped.workspace} workspaces={Array.from(new Set([...(project?.inspection?.workspaces || []), scoped.workspace]))} cliDefault={project?.inspection?.cliDefault} onSwitch={ws => requestSwitch(contextPath(scoped.projectId, ws, isExplorerView(view) ? view : 'Resources'))} onCreate={setCreatingWorkspace} createDisabled={!project ? 'The project is still loading.' : !project.workspaceActions?.change ? project.workspaceActions?.reason || 'Workspace changes are unavailable.' : project.busy ? 'A command is running for this project.' : undefined} onManage={() => requestSwitch(projectPath(scoped.projectId))} /> :navMode === 'launch' && !onHub ? <div className="workspace-pill" title="Selected in this folder's CLI data directory. Hclaro reads it and never changes it. Save the project to the Hub to read other workspaces in their own tabs."><Layers3 size={14} aria-hidden="true" /><span className="sr-only">Workspace</span><strong className="mono">{w?.info.workspace || '—'}</strong><span className="hub-tag hub-tag-quiet">CLI</span></div> : undefined;
  const heading = route.kind === 'launch' || route.kind === 'context' ? pageOf(view) : globalPages[route.kind];
  return <div className={`app density-${preferences.density} ${compact ? 'sidebar-compact' : ''} ${navOpen ? 'nav-open' : ''}`}>
  <a className="skip-link" href="#main-content">Skip to workspace</a>
  <Sidebar id="app-sidebar" context={navContext} compact={compact} onToggleCompact={() => changePreference({ sidebar: compact ? 'expanded' : 'compact' })} onCloseDrawer={() => {
      setNavOpen(false);
      menuButton.current?.focus();
    }} operationRunning={!!runningOperation} onSelect={go} onHome={() => {
      setNavOpen(false);
      setView('Overview');
    }} />
  {navOpen && <div className="sidebar-backdrop" aria-hidden="true" onClick={() => setNavOpen(false)} />}
  <div className="workspace-shell">
   <header className="topbar" aria-label="Top bar"><Button ref={menuButton} variant="ghost" size="icon" className="nav-toggle" aria-label="Open navigation" aria-expanded={navOpen} aria-controls="app-sidebar" onClick={() => setNavOpen(true)}><Menu size={17} /></Button>
    <div className="context-switcher"><ProjectSwitcher project={currentProject} targets={targets} onSwitch={requestSwitch} onAdd={() => setAddingProject(true)} addDisabled={!projects.data?.registry || projects.data.registry.status === 'ready' ? undefined : 'The project registry is read-only.'} />{workspaceControl}</div>
    {scoped && productionLike(scoped.workspace, project?.alias) && <ProductionBadge />}
    <div className="topbar-actions">
     {!onHub && <WarningChips workspace={w} gitPrefix={gitBase} onOpen={setView} />}
     <Button variant="outline" size="small" className="topbar-search" onClick={() => setPaletteOpen(true)}><Search size={14} aria-hidden="true" /><span className="hide-small">Search</span><kbd aria-hidden="true">⌘K</kbd></Button>
     {profileProject ? <ContextSelector projectId={profileProject} selection={profile} workspaces={scoped ? project?.inspection?.workspaces : undefined} onChosen={p => {
        // A profile that selects a workspace opens that workspace in this tab.
        if (scoped && p?.workspace && p.workspace !== scoped.workspace) navigate(contextPath(scoped.projectId, p.workspace, isExplorerView(view) ? view : 'Resources'));
      }} /> : !scoped && !onHub && w && <span className="context-item muted" title="Execution profiles belong to Hub projects. Save this project to the Hub to use them.">Profile: none</span>}
     {scoped ? <Button variant="ghost" size="icon" aria-label="Read state again" title="Read this workspace's recorded state again. No refresh is run." onClick={reread} disabled={w?.status === 'loading'}><RefreshCcw size={15} /></Button> : !onHub && !noLaunch && <Button variant="ghost" size="icon" aria-label="Read state again" title="Inspect this folder and read its recorded state again, as at startup. No init, plan or refresh is run." onClick={() => void rereadLaunch()} disabled={rereading || w?.status === 'loading' || !!runningOperation}><RefreshCcw size={15} /></Button>}
    </div>
   </header>
   <main id="main-content" tabIndex={-1} className="main-content">
    {route.kind !== 'hub' && <PageHeader title={heading.title} chip={heading.chip} count={browsing ? total : undefined}>{browsing && <div className="search-field"><Search size={15} aria-hidden="true" /><input ref={searchRef} value={search} onChange={e => setSearch(e.target.value)} placeholder="Search addresses, types, providers…" aria-label="Search resources" />{search && <button className="clear-search" aria-label="Clear search" onClick={() => setSearch('')}><X size={13} /></button>}</div>}</PageHeader>}
    {!onHub && (!scoped || hubExecution) && isImportTab(view) && <ImportDiscoveryTabs view={view} onChange={setView} />}
    {route.kind === 'external' ? <ExternalPlanPage id={route.planId} copy={copy} /> : historyPage ? <HistoryView copy={copy} /> : comparing ? <CompareView copy={copy} /> : route.kind === 'hub' ? <HubView notify={setNotice} /> : route.kind === 'project' ? <ProjectView id={route.projectId} /> : view === 'Settings' ? <SettingsPanel preferences={preferences} changePreference={changePreference} project={profileProject ? { id: profileProject, name: currentProject.name } : undefined} /> : view === 'Assistant' ? <AssistantPage scope={readScope} project={scoped ? opened.data?.alias || 'this project' : w?.info.project || 'this project'} workspace={scoped ? scoped.workspace : w?.info.workspace || 'default'} noProject={noLaunch} onSettings={() => setView('Settings')} /> : scoped && pageOf(view).scope === 'execution' ? !hubExecution ? session.isPending ? <div className="empty-state" role="status"><LoaderCircle className="spin" /></div> : <ErrorState title="Hub workspaces are read-only in this session" message="Hub execution is off (Hclaro was started with --no-hub-execution). Plans and applies run only for the project opened from the terminal. Nothing ran." /> : opened.error ? <ErrorState title="Unable to open this workspace" message={opened.error.message} retry={() => {
          void opened.refetch();
        }} retryLabel="Try again" /> : workspace.error ? <ErrorState message={workspace.error.message} retry={closed ? reread : () => {
          void workspace.refetch();
        }} retryLabel={closed ? 'Open again' : undefined} /> : !opened.data || !planScope || !w || w.status === 'loading' ? <div className="empty-state" role="status"><LoaderCircle className="spin" /><p>Opening this workspace…</p></div> : view === 'Plans' ? <PlansView source={gitBase !== undefined ? { prefix: gitBase, editor: preferences.editor, notify: setNotice } : undefined} key={opened.data.id} scope={planScope} project={opened.data.alias} profileId={profile.selected} workspaceStatus={w?.status} planId={scoped.planId} choosePlan={id => navigate(contextPath(scoped.projectId, scoped.workspace, 'Plans', id))} replace={pendingReplace} clearReplace={() => setPendingReplace(undefined)} reopen={reread} copy={copy} openDrift={() => navigate(contextPath(scoped.projectId, scoped.workspace, 'Drift'))} openHistory={() => navigate(globalPages.history.path)} openGit={gitBase !== undefined ? () => navigate(contextPath(scoped.projectId, scoped.workspace, 'Git')) : undefined} /> : view === 'Import' ? <ImportView key={`${opened.data.id}:${importPrefill?.token ?? 'manual'}`} scope={planScope} reopen={reread} workspaceStatus={w?.status} copy={copy} prefill={importPrefill} clearPrefill={() => setImportPrefill(undefined)} onStarted={() => navigate(contextPath(scoped.projectId, scoped.workspace, 'Plans'))} /> : view === 'Discovery' ? <DiscoveryView key={opened.data.id} scope={planScope} reopen={reread} workspaceStatus={w?.status} copy={copy} openResource={id => {
          setSelected(id);
          setView('Resources');
        }} onPrepared={prefill => {
          setImportPrefill(prefill);
          setView('Import');
        }} /> : view === 'Drift' ? <DriftView key={opened.data.id} scope={planScope} reopen={reread} project={opened.data.alias} workspaceStatus={w?.status} copy={copy} source={gitBase !== undefined ? { prefix: gitBase, editor: preferences.editor, notify: setNotice } : undefined} openResource={id => {
          setSelected(id);
          setView('Resources');
        }} runPlan={() => setView('Plans')} /> : view === 'Graph' ? <GraphView key={opened.data.id} scope={planScope} reopen={reread} project={opened.data.alias} workspaceStatus={w?.status} copy={copy} openResource={id => {
          setSelected(id);
          setView('Resources');
        }} openPlan={id => navigate(contextPath(scoped.projectId, scoped.workspace, 'Plans', id))} /> : <OperationsView key={opened.data.id} scope={planScope} openPlans={() => setView('Plans')} openPlan={id => navigate(contextPath(scoped.projectId, scoped.workspace, 'Plans', id))} /> : view === 'Plans' ? <PlansView source={gitBase !== undefined ? { prefix: gitBase, editor: preferences.editor, notify: setNotice } : undefined} project={w?.info.project || 'this project'} profileId={profile.selected} workspaceStatus={w?.status} planId={planId} choosePlan={setPlanId} replace={pendingReplace} clearReplace={() => setPendingReplace(undefined)} openPreflight={planRequested} preflightOpened={() => setPlanRequested(false)} copy={copy} openDrift={() => setView('Drift')} openHistory={() => navigate(globalPages.history.path)} openGit={gitBase !== undefined ? () => setView('Git') : undefined} inspectImpact={(id, address) => {
          setGraphFocus({ planId: id, address });
          setView('Graph');
        }} /> : view === 'Graph' ? <GraphView key={graphFocus ? `${graphFocus.planId}:${graphFocus.address}` : 'graph'} project={w?.info.project || 'this project'} profileId={profile.selected} workspaceStatus={w?.status} focus={graphFocus} copy={copy} openResource={id => {
          setSelected(id);
          setView('Resources');
        }} openPlan={id => {
          setPlanId(id);
          setView('Plans');
        }} /> : view === 'Drift' ? <DriftView project={w?.info.project || 'this project'} profileId={profile.selected} workspaceStatus={w?.status} copy={copy} source={gitBase !== undefined ? { prefix: gitBase, editor: preferences.editor, notify: setNotice } : undefined} openResource={id => {
          setSelected(id);
          setView('Resources');
        }} runPlan={() => {
          setPlanRequested(true);
          setPlanId(undefined);
          setView('Plans');
        }} /> : view === 'Discovery' ? <DiscoveryView profileId={profile.selected} workspaceStatus={w?.status} copy={copy} openResource={id => {
          setSelected(id);
          setView('Resources');
        }} onPrepared={prefill => {
          setImportPrefill(prefill);
          setView('Import');
        }} /> : view === 'Import' ? <ImportView key={importPrefill?.token ?? 'manual'} workspaceStatus={w?.status} profileId={profile.selected} copy={copy} prefill={importPrefill} clearPrefill={() => setImportPrefill(undefined)} onStarted={() => {
          setPlanId(undefined);
          setView('Plans');
          void operations.refetch();
        }} /> : view === 'Operations' ? <OperationsView openPlans={() => setView('Plans')} openPlan={id => {
          setPlanId(id);
          setView('Plans');
        }} /> : view === 'Git' && gitBase !== undefined ? <GitView projectId={scoped?.projectId} workspace={w?.info.workspace} editor={preferences.editor} notify={setNotice} /> : view === 'Tools' && !scoped ? projects.isPending ? <div className="empty-state" role="status"><LoaderCircle className="spin" /><p>Looking up this folder in the Hub…</p></div> : <LaunchTools workspace={launchToolsWorkspace} registered={!!launchProject} onOpen={openLaunchTools} onOpenNewTab={() => launchProject && openInNewTab(contextPath(launchProject.id, launchToolsWorkspace, 'Tools'))} onSave={openLaunchTools} /> : view === 'Tools' && scoped ? opened.data ? <ToolsView context={opened.data} /> : opened.error ? <ErrorState title="Unable to open this workspace" message={opened.error.message} retry={() => {
          void opened.refetch();
        }} retryLabel="Try again" /> : <div className="empty-state" role="status"><LoaderCircle className="spin" /><p>Opening this workspace…</p></div> : opened.error ? <ErrorState title="Unable to open this workspace" message={opened.error.message} retry={() => {
          void opened.refetch();
        }} retryLabel="Try again" /> : opened.isPending && scoped || workspace.isPending || w?.status === 'loading' ? <div className="empty-state" role="status"><LoaderCircle className="spin" /><h2>Reading your workspace</h2><p>{scoped ? <>Reading the recorded state of <strong>{scoped.workspace}</strong> through the local CLI with a per-command <code>TF_WORKSPACE</code>. No plan, refresh or workspace selection is run.</> : 'Inspecting recorded state through the local CLI. No plan or refresh is run.'}</p></div> : workspace.error ? <ErrorState message={workspace.error.message} retry={closed ? reread : () => {
          void workspace.refetch();
        }} retryLabel={closed ? 'Open again' : undefined} /> : w?.diagnostic ? <ErrorState title={diagnosticTitles[w.diagnostic.code] || 'Workspace needs attention'} message={w.diagnostic.message} retry={scoped ? reread : noLaunch ? undefined : () => void rereadLaunch()} retryLabel="Read again" /> : w && <>
     {view === 'Resources' && <>
      <div className="filter-row resource-filters"><select aria-label="Filter provider" value={provider} onChange={e => {
                setProvider(e.target.value);
                setPage(0);
              }}><option value="">All providers</option>{Object.keys(w.providers).sort().map(p => <option key={p} value={p}>{providerName(p)}</option>)}</select><select aria-label="Filter resource type" value={type} onChange={e => {
                setType(e.target.value);
                setPage(0);
              }}><option value="">All types</option>{Object.keys(w.types).sort().map(t => <option key={t}>{t}</option>)}</select><select aria-label="Filter module" value={module ?? '*'} onChange={e => chooseModule(e.target.value === '*' ? undefined : e.target.value)}><option value="*">All modules</option>{w.modules.map(m => <option key={m.address} value={m.address}>{m.address || 'Root module'}</option>)}</select><select aria-label="Filter resource mode" value={mode} onChange={e => {
                setMode(e.target.value);
                setPage(0);
              }}><option value="">Managed & data</option><option value="managed">Managed resources</option><option value="data">Data sources</option></select>{filtered && <Button variant="ghost" size="small" onClick={resetFilters}><X size={12} />Reset</Button>}
       <div className="filter-row-end"><span>Group by</span><Segmented label="Group by" value={groupBy} onChange={setGroupBy} options={[{ value: 'none', label: 'None' }, { value: 'type', label: 'Type' }, { value: 'module', label: 'Module' }]} /><select aria-label="Sort" value={sort} onChange={e => {
                setSort(e.target.value as 'asc' | 'desc');
                setPage(0);
              }}><option value="asc">A–Z</option><option value="desc">Z–A</option></select></div></div>
      {selection.size > 0 && <div className="selection-bar" role="region" aria-label="Selection"><span><strong>{selection.size}</strong> selected</span><Button size="small" onClick={() => void copy(checked.map(r => r.address).join('\n'), 'Addresses')}>Copy addresses</Button><Button variant="outline" size="small" onClick={() => void copy(targetFlags(checked.map(r => r.address)), '-target flags')}>Copy -target flags</Button>{(!scoped || hubExecution) && <Button variant="outline" size="small" disabled={!!replaceBlocked} title={replaceBlocked ?? `Plan a replacement of the ${replaceTargets.length} managed instance${replaceTargets.length === 1 ? '' : 's'} selected.`} onClick={() => {
                  setPendingReplace(replaceTargets);
                  setView('Plans');
                }}><RefreshCcw size={12} />Plan replacement…</Button>}{(!scoped || hubExecution) && <Button variant="outline" size="small" disabled={!!removeBlocked} title={removeBlocked ?? `Stop managing the ${removeTargets.length} selected instance${removeTargets.length === 1 ? '' : 's'} with a removed block. The objects are kept.`} onClick={() => setRemoving(removeTargets)}><Unlink size={12} />Stop managing…</Button>}{scoped && <Button variant="outline" size="small" disabled={selection.size > 200} title={selection.size > 200 ? 'Compare takes at most 200 selected resources.' : 'Compare these resources with another workspace. Nothing runs until you press Compare.'} onClick={() => {
                  prefillCompare({ projectId: scoped.projectId, workspace: scoped.workspace, ...profile.selected ? { profileId: profile.selected } : {} }, checked.map(r => r.address));
                  navigate(globalPages.compare.path);
                }}><GitCompareArrows size={12} />Add to Compare</Button>}<Button variant="ghost" size="small" onClick={() => setSelection(new Map())}><X size={12} />Clear</Button></div>}
      <section ref={listRef} className="resource-list" aria-label="Resource list">
        {resources.isPending ? <div role="status" className="empty-state"><LoaderCircle className="spin" /><p>Loading resources…</p></div> : resources.error ? <ErrorState message={resources.error.message} retry={() => {
                  void resources.refetch();
                }} /> : resources.data?.total === 0 ? <EmptyState icon={<Box size={28} />} title={filtered ? 'No matching resources' : 'A clean slate'} action={filtered && <Button variant="outline" onClick={resetFilters}>Clear filters</Button>}>{filtered ? 'Try a different search or clear your filters.' : 'The state contains no resource instances. Hclaro reads state without creating resources.'}</EmptyState> : <><ResourceTable resources={resources.data?.resources ?? []} groupCounts={resources.data?.groups} groupBy={groupBy} showProvider={Object.keys(w.providers).length > 1} drift={drift} selected={new Set(selection.keys())} onSelectedChange={choose} active={selected} onOpen={setSelected} density={preferences.density} /><div className="pagination"><span>{page * 50 + 1}–{Math.min((page + 1) * 50, resources.data?.total || 0)} of {resources.data?.total}</span><div><Button variant="ghost" size="icon" aria-label="Previous page" disabled={page === 0} onClick={() => setPage(page - 1)}><ArrowLeft size={14} /></Button><span>{page + 1} / {Math.ceil((resources.data?.total || 1) / 50)}</span><Button variant="ghost" size="icon" aria-label="Next page" disabled={(page + 1) * 50 >= (resources.data?.total || 0)} onClick={() => setPage(page + 1)}><ArrowRight size={14} /></Button></div></div></>}
      </section>
      {selected && <Inspector key={`${readScope ? scopeKey(readScope) : 'none'}:${selected}`} reveal={readScope?.kind === 'context' ? path => revealValue(readScope, selected, path) : undefined} resource={detail.data} loading={detail.isPending} error={detail.error?.message} close={() => setSelected(undefined)} copy={copy} source={gitBase !== undefined && readScope && detail.data ? { path: scopedPath(readScope, `resources/${detail.data.id}/source`), prefix: gitBase } : undefined} editor={preferences.editor} notify={setNotice} drift={drift(selected)} ai={readScope} />}
     </>}
     {view === 'Overview' && <Overview workspace={w} scope={planScope} gitPrefix={gitBase} root={w.context?.rootPath ?? (scoped ? undefined : launchRoot)} drift={driftScans.data?.scans} open={setView} chooseType={t => {
            resetFilters();
            setType(t);
            setView('Resources');
          }} chooseMode={m => {
            resetFilters();
            setMode(m);
            setView('Resources');
          }} />}
     {view === 'Modules' && <ModulesGrid modules={w.modules} stop={(!scoped || hubExecution) ? { blocked: moduleStopBlocked, onStop: a => setRemoving([a]) } : undefined} open={address => {
              resetFilters();
              setGroupBy('module');
              // shortcut: the server's module filter is exact, so a module with its children is found by address prefix (a deeper module of the same name matches too); add a prefix filter server-side if that misleads.
              if (address) setSearch(`${address}.`);
              chooseModule(address ? undefined : '');
            }} />}
     {view === 'Providers' && <ProvidersView engine={w.info.engine} providers={w.providers} lockfile={w.info.providerLock} locks={w.info.locks} lockError={w.info.lockError} required={requiredProviders} open={p => {
              resetFilters();
              setProvider(p);
              setGroupBy('type');
              setView('Resources');
            }} />}
     
    </>}
   </main>
  </div>
  {pendingSwitch && <ConfirmSwitch items={unsaved} onCancel={() => setPendingSwitch(undefined)} onConfirm={() => {
      const path = pendingSwitch;
      setPendingSwitch(undefined);
      navigate(path);
    }} />}
  {paletteOpen && <CommandPalette context={navContext} targets={targets} resourceScope={ready ? readScope : undefined} addDisabled={!!projects.data?.registry && projects.data.registry.status !== 'ready'} onClose={() => setPaletteOpen(false)} onSwitch={requestSwitch} onPage={go} onAction={a => {
      if (a === 'add') setAddingProject(true);
      else if (a === 'plans' && navMode === 'launch') {
        setPlanRequested(true);
        setView('Plans');
      } else go(navItem(a));
    }} onResource={id => {
      setSelected(id);
      setView('Resources');
    }} />}
  {addingProject && <AddProjectDialog onClose={() => setAddingProject(false)} onAdded={p => {
      setAddingProject(false);
      setNotice(`${p.alias} added`);
      void projects.refetch();
    }} />}
  {creatingWorkspace !== undefined && scoped && <WorkspaceDialog projectId={scoped.projectId} profileId={profile.selected} action="new" initialName={creatingWorkspace} onClose={() => {
      setCreatingWorkspace(undefined);
      void projects.refetch();
    }} onFinished={() => void projects.refetch()} onOpen={ws => {
      setCreatingWorkspace(undefined);
      requestSwitch(contextPath(scoped.projectId, ws, isExplorerView(view) ? view : 'Resources'));
    }} />}
  <UpdateNotice />
  {removing && planScope && <RemovedDialog scope={planScope} addresses={removing} onClose={() => setRemoving(undefined)} onWritten={file => {
    setNotice(`${file} written. Run a plan: it should show only forget actions.`);
    setSelection(new Map());
    setPlanRequested(true);
    setPlanId(undefined);
    setView('Plans');
  }} />}
  {notice && <div role="status" className="toast"><Check size={15} />{notice}<button aria-label="Dismiss notification" onClick={() => setNotice('')}><X size={13} /></button></div>}
 </div>;
}
