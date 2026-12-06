import { readFileSync } from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { routing } from '@/i18n/routing';
import { PANEL_CODES } from '@/lib/api/types';

type Tree = { [key: string]: string | Tree };

function load(locale: string): Tree {
  return JSON.parse(readFileSync(path.join(import.meta.dirname, `${locale}.json`), 'utf8')) as Tree;
}

// leaves maps every message key (a.b.c) to its text.
function leaves(tree: Tree, prefix = ''): Map<string, string> {
  const out = new Map<string, string>();
  for (const [key, value] of Object.entries(tree)) {
    const full = prefix ? `${prefix}.${key}` : key;
    if (typeof value === 'string') {
      out.set(full, value);
    } else {
      for (const [k, v] of leaves(value, full)) out.set(k, v);
    }
  }
  return out;
}

function placeholders(text: string): string[] {
  return [...text.matchAll(/\{(\w+)\}/g)].map((m) => m[1] ?? '').sort();
}

describe('message files', () => {
  const [base, ...others] = routing.locales;
  const baseLeaves = leaves(load(base));

  it('walk enough keys to mean something', () => {
    expect(baseLeaves.size).toBeGreaterThan(100);
  });

  it.each(others)('%s has exactly the keys of the default locale', (locale) => {
    const keys = [...leaves(load(locale)).keys()].sort();
    expect(keys).toEqual([...baseLeaves.keys()].sort());
  });

  it.each(others)('%s uses the same placeholders in every message', (locale) => {
    const other = leaves(load(locale));
    for (const [key, text] of baseLeaves) {
      expect(placeholders(other.get(key) ?? ''), key).toEqual(placeholders(text));
    }
  });

  it.each(routing.locales)('%s has no empty message', (locale) => {
    for (const [key, text] of leaves(load(locale))) {
      expect(text.trim(), key).not.toBe('');
    }
  });

  it('carries the panel-only lang codes', () => {
    for (const code of Object.values(PANEL_CODES)) {
      expect(baseLeaves.has(`apiErrors.${code}`), code).toBe(true);
    }
  });
});
