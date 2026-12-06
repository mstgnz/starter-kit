import type { FieldError } from './types';

// ApiError is a failed call: the HTTP status, the lang code a form looks up under
// apiErrors, the API's English message and, for a 422, the invalid fields.
export class ApiError extends Error {
  readonly status: number;
  readonly langCode: string;
  readonly fields: FieldError[];

  constructor(status: number, langCode: string, message: string, fields: FieldError[] = []) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.langCode = langCode;
    this.fields = fields;
  }
}
