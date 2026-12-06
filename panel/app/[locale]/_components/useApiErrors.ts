'use client';

import { useTranslations, type Messages } from 'next-intl';
import { useCallback } from 'react';
import { ApiError } from '@/lib/api/errors';
import { PANEL_CODES } from '@/lib/api/types';

export type FormErrors = { form: string | null; fields: Record<string, string> };

export const NO_ERRORS: FormErrors = { form: null, fields: {} };

type ApiErrorCode = keyof Messages['apiErrors'];

// useApiErrors turns a failed call into text: each invalid field under its name, anything
// else as one form message. Codes map to apiErrors in the message files; an unknown code
// falls back to UNKNOWN.
export function useApiErrors(): (err: unknown) => FormErrors {
  const t = useTranslations('apiErrors');
  return useCallback(
    (err: unknown): FormErrors => {
      // The code comes from the API at runtime; has() is the check the cast stands for.
      const text = (code: string) => {
        const key = code as ApiErrorCode;
        return t.has(key) ? t(key) : t(PANEL_CODES.unknown);
      };
      if (!(err instanceof ApiError)) return { form: text(PANEL_CODES.unknown), fields: {} };
      if (err.fields.length === 0) return { form: text(err.langCode), fields: {} };
      return { form: null, fields: Object.fromEntries(err.fields.map((f) => [f.field, text(f.lang_code)])) };
    },
    [t],
  );
}
