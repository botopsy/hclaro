import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { FolderTree, Network } from 'lucide-react';
import { send } from '../api';
import { errorMessage } from '../lib/errorMessage';
import { providerChecksQuery, type ProviderCheck } from '../lib/providerChecks';
import type { Module } from '../types';
import { moduleName, providerName } from '../lib/format';
import { behind, satisfies } from '../lib/constraint';

// moduleCards is the root module plus one card per top-level module, each with every module nested under it.
export function moduleCards(modules: Module[]) {
  const top = modules.filter(m => !m.parent);
  return top.map(m => {
    const children = m.address ? modules.filter(c => c.address.startsWith(`${m.address}.module.`)) : [];
    return { module: m, children, total: children.reduce((n, c) => n + c.count, m.count) };
  });
}

// stop adds Stop managing… to every module call card (not the root); blocked is the disabled reason.
export function ModulesGrid({ modules, open, stop }: { modules: Module[]; open: (address: string) => void; stop?: { blocked?: string; onStop: (address: string) => void } }) {
  return <div className="card-grid module-grid">{moduleCards(modules).map(({ module: m, children, total }) => <article className="directory-card" key={m.address} aria-label={moduleName(m.address)}>
    <header><span className="tile-icon" aria-hidden="true"><FolderTree size={16} /></span><div><h2>{moduleName(m.address)}</h2><span className="mono">{m.address || 'root'}</span></div></header>
    <p className="directory-count"><strong>{total.toLocaleString()}</strong> {total === 1 ? 'resource' : 'resources'}</p>
    {children.length > 0 && <section className="directory-children" aria-label="Child modules"><h3>Child modules</h3><ul>{children.map(c => <li key={c.address} className="mono"><span>{moduleName(c.address.slice(m.address.length + 1))}</span><span>{c.count}</span></li>)}</ul></section>}
    <div className="card-actions"><button type="button" className="link-button" onClick={() => open(m.address)}>View resources →</button>
     {stop && m.address && <button type="button" className="link-button" disabled={!!stop.blocked} title={stop.blocked ?? `Stop managing every resource in ${m.address} with a removed block. The objects are kept.`} aria-label={`Stop managing ${m.address}`} onClick={() => stop.onStop(m.address)}>Stop managing…</button>}</div>
  </article>)}</div>;
}

type LockedProvider = { version: string; constraints?: string };

// ProvidersGrid shows the locked version from .terraform.lock.hcl. required lists the
// configuration constraints per source from the latest Tools > Providers run (if there is one);
// a locked version outside them gets a note.
export function ProvidersGrid({ providers, lockfile, locks, lockError, required, checks, canCheck, checking, onCheck, open }: { providers: Record<string, number>; lockfile: boolean; locks?: Record<string, LockedProvider>; lockError?: boolean; required?: Record<string, string[]>; checks?: Record<string, ProviderCheck>; canCheck?: boolean; checking?: string; onCheck?: (source: string) => void; open: (provider: string) => void }) {
  return <div className="card-grid provider-grid">{Object.entries(providers).sort().map(([p, count]) => {
    const locked = locks?.[p];
    const constraints = [...new Set(required?.[p] ?? [])];
    const check = checks?.[p];
    const mismatch = locked && constraints.some(c => satisfies(locked.version, c) === false);
    return <article className="directory-card" key={p} aria-label={providerName(p)}>
    <header><span className="tile-icon" aria-hidden="true"><Network size={16} /></span><div><h2>{providerName(p)}</h2><span className="mono">{p || 'Provider not recorded'}</span></div></header>
    <dl>
     <dt>Version</dt>{locked ? <dd className="mono">{locked.version}</dd>
      : <dd className="tone-warn">{!lockfile ? 'Unknown: no lockfile' : lockError ? 'Lockfile could not be read' : 'Not in the lockfile'}</dd>}
     <dt>Constraint</dt><dd className={constraints.length ? 'mono' : 'muted'}>{constraints.length ? constraints.join(' and ') : 'Run Tools › Providers'}</dd>
     <dt>Resources</dt><dd>{count.toLocaleString()}</dd>
     {check && <><dt>Latest</dt><dd className={check.latest ? 'mono' : 'muted'}>{check.latest ? <>{check.latest}{locked && behind(locked.version, check.latest) ? <span className="muted"> · {behind(locked.version, check.latest)}</span> : null}</> : check.skipped || check.error}</dd></>}
    </dl>
    {mismatch && <p className="tone-warn" role="note">Lock does not match constraint, run init -upgrade</p>}
    <div className="card-actions"><button type="button" className="link-button" onClick={() => open(p)}>View resources →</button>
     {canCheck && onCheck && p && <button type="button" className="link-button" disabled={!!checking} title="Sends this provider's source name (such as hashicorp/aws) to the public registry, and nothing else." aria-label={`Check ${providerName(p)} for updates`} onClick={() => onCheck(p)}>{checking === p ? 'Checking…' : 'Check for updates'}</button>}</div>
  </article>;
  })}</div>;
}

// ProvidersView adds a per-provider "Check for updates" button when the opt-in setting is on.
// Results live in this component only: leaving the page drops them, nothing is stored.
export function ProvidersView({ engine, ...grid }: { engine: string } & Parameters<typeof ProvidersGrid>[0]) {
  const state = useQuery(providerChecksQuery).data;
  const [checks, setChecks] = useState<Record<string, ProviderCheck>>({});
  const [checking, setChecking] = useState('');
  const [error, setError] = useState('');
  async function run(source: string) {
    setChecking(source);
    setError('');
    try {
      const r = await send<{ results: ProviderCheck[] }>('POST', 'provider-checks/run', { engine: engine.toLowerCase().includes('tofu') ? 'opentofu' : 'terraform', sources: [source] });
      setChecks(c => ({ ...c, ...Object.fromEntries(r.results.map(x => [x.source, x])) }));
    } catch (e) {
      setError(errorMessage(e, 'Provider versions could not be checked.'));
    } finally {
      setChecking('');
    }
  }
  return <>
   {error && <p className="dialog-error" role="alert">{error}</p>}
   <ProvidersGrid {...grid} checks={checks} canCheck={!!state?.available && state.enabled} checking={checking} onCheck={source => void run(source)} />
  </>;
}
