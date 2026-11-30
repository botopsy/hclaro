// satisfies reports whether a locked provider version meets a Terraform version constraint such
// as ">= 4.0, < 6.0" or "~> 5.1". It returns undefined when either side is not plain numeric
// (a prerelease, an unknown operator), so the page shows no note rather than a wrong one.
const num = (v: string) => (/^\d+(\.\d+){0,2}$/.test(v) ? v.split('.').map(Number) : undefined);
const pre = /^(\d+\.\d+\.\d+)-[0-9A-Za-z.-]+$/;
const cmp = (a: number[], b: number[]) => {
  for (let i = 0; i < 3; i++) if ((a[i] ?? 0) !== (b[i] ?? 0)) return (a[i] ?? 0) - (b[i] ?? 0);
  return 0;
};

export function satisfies(version: string, constraint: string): boolean | undefined {
  // A prerelease matches only an exact constraint on that same version (Terraform's rule).
  const isPre = pre.test(version);
  const v = num(isPre ? version.split('-')[0] : version);
  if (!v) return undefined;
  let ok = true;
  for (const part of constraint.split(',')) {
    const m = /^\s*(=|!=|>=|<=|>|<|~>)?\s*(\S+)\s*$/.exec(part);
    const c = m && (num(m[2]) ?? (pre.test(m[2]) ? num(m[2].split('-')[0]) : undefined));
    if (!m || !c) return undefined;
    if (isPre) {
      if ((m[1] ?? '=') !== '=' && m[1] !== undefined || !/^\d/.test(m[2])) return false;
      ok &&= m[2] === version;
      continue;
    }
    const d = cmp(v, c);
    switch (m[1] ?? '=') {
      case '=': ok &&= d === 0; break;
      case '!=': ok &&= d !== 0; break;
      case '>': ok &&= d > 0; break;
      case '>=': ok &&= d >= 0; break;
      case '<': ok &&= d < 0; break;
      case '<=': ok &&= d <= 0; break;
      case '~>': {
        // ~> 5.1 allows 5.x from 5.1; ~> 5.1.2 allows 5.1.x from 5.1.2: the last given part may rise.
        const upper = c.slice(0, Math.max(c.length - 1, 1));
        ok &&= d >= 0 && upper.every((p, i) => v[i] === p);
        break;
      }
    }
  }
  return ok;
}

// behind says how far a locked version is behind the latest stable one, or undefined when either
// is not plain numeric.
export function behind(locked: string, latest: string): string | undefined {
  const [l, n] = [num(pre.test(locked) ? locked.split('-')[0] : locked), num(latest)];
  if (!l || !n) return undefined;
  if (n[0] > l[0]) return 'New major version available';
  if (n[0] < l[0] || cmp(l, n) >= 0) return 'Up to date';
  const minors = (n[1] ?? 0) - (l[1] ?? 0);
  return minors > 0 ? `${minors} minor version${minors === 1 ? '' : 's'} behind` : 'Patch update available';
}
