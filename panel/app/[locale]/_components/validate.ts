import type { Messages } from 'next-intl';
import { z } from 'zod';
import type { FormErrors } from './useApiErrors';

// Client checks only what needs no business rule: a field is filled, two passwords match.
// Email format and password policy are the API's to decide (WEAK_PASSWORD, INVALID_EMAIL),
// so the panel cannot drift from them. An issue's message is a key under validation.

type ValidationKey = keyof Messages['validation'];

const message = (key: ValidationKey) => ({ error: key });

export const requiredText = z.string().trim().min(1, message('required'));
export const requiredSecret = z.string().min(1, message('required'));
export const MISMATCH = message('mismatch');

type Translate = { (key: ValidationKey): string; has(key: ValidationKey): boolean };

export function validate<T>(
  schema: z.ZodType<T>,
  values: unknown,
  t: Translate,
): { ok: true; data: T } | { ok: false; errors: FormErrors } {
  const parsed = schema.safeParse(values);
  if (parsed.success) return { ok: true, data: parsed.data };
  const fields: Record<string, string> = {};
  for (const issue of parsed.error.issues) {
    const field = String(issue.path[0] ?? '');
    const key = issue.message as ValidationKey;
    fields[field] ??= t.has(key) ? t(key) : t('required');
  }
  return { ok: false, errors: { form: null, fields } };
}

// formValues reads the named fields of a submitted form as strings. A field the browser
// leaves out of the form data (a disabled control, a selected disabled option) reads as ''.
export function formValues<K extends string>(form: HTMLFormElement, names: readonly K[]): Record<K, string> {
  const data = new FormData(form);
  const out = {} as Record<K, string>;
  for (const name of names) {
    const v = data.get(name);
    out[name] = typeof v === 'string' ? v : '';
  }
  return out;
}
