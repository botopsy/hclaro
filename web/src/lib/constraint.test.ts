import { describe, expect, it } from 'vitest';
import { satisfies } from './constraint';

describe('satisfies', () => {
  it.each([
    ['5.31.0', '~> 5.0', true], ['6.0.0', '~> 5.0', false], ['5.0.9', '~> 5.1', false],
    ['5.1.4', '~> 5.1.2', true], ['5.2.0', '~> 5.1.2', false],
    ['4.5.0', '>= 4.0, < 6.0', true], ['6.0.0', '>= 4.0, < 6.0', false],
    ['3.6.0', '3.6.0', true], ['3.6.0', '= 3.6.1', false], ['3.6.0', '!= 3.6.0', false]
  ])('%s against %s', (v, c, want) => expect(satisfies(v, c)).toBe(want));
  it('lets a prerelease match only its exact version', () => {
    expect(satisfies('5.0.0-beta1', '~> 5.0')).toBe(false);
    expect(satisfies('5.0.0-beta1', '5.0.0-beta1')).toBe(true);
    expect(satisfies('5.0.0-beta1', '= 5.0.0-beta2')).toBe(false);
  });
  it('says nothing for what it cannot read', () => {
    expect(satisfies('5.0.0', '~> 5.x')).toBeUndefined();
    expect(satisfies('5.0.0', '^5')).toBeUndefined();
  });
});

import { behind } from './constraint';
describe('behind', () => {
  it.each([
    ['5.1.0', '5.31.0', '30 minor versions behind'], ['5.30.0', '5.31.0', '1 minor version behind'],
    ['5.31.0', '6.1.0', 'New major version available'], ['5.31.0', '5.31.0', 'Up to date'],
    ['5.31.0', '5.31.2', 'Patch update available'], ['5.31.0', '5.2.0', 'Up to date'], ['5.0.0-rc1', '5.1.0', '1 minor version behind']
  ])('%s vs %s', (a, b, want) => expect(behind(a, b)).toBe(want));
});
