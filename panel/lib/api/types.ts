import { z } from 'zod';

// Shapes of the Go API contract (api/internal/handler). The envelope and the session are
// checked at runtime: the envelope because every caller branches on it, the session
// because its tokens become cookies.

export type FieldError = { field: string; lang_code: string; message: string };

export type Envelope<T> = {
  success: boolean;
  code: number;
  lang_code: string;
  message: string;
  data: T;
};

const envelopeSchema = z.object({
  success: z.boolean(),
  code: z.number().int(),
  lang_code: z.string().min(1),
  message: z.string(),
  data: z.unknown(),
});

// parseEnvelope returns the envelope in body, or null when body is not one. data keeps
// the type the caller names; the Go handler tests pin each route's data shape.
export function parseEnvelope<T>(body: unknown): Envelope<T> | null {
  const parsed = envelopeSchema.safeParse(body);
  if (!parsed.success) return null;
  return { ...parsed.data, data: parsed.data.data as T };
}

const fieldErrorSchema = z.object({ field: z.string(), lang_code: z.string(), message: z.string() });

// fieldErrors reads the invalid fields of a 422 envelope; any other data gives none.
export function fieldErrors(data: unknown): FieldError[] {
  const parsed = z.array(fieldErrorSchema).safeParse(data);
  return parsed.success ? parsed.data : [];
}

export const USER_STATUSES = ['invited', 'active', 'disabled'] as const;
export type UserStatus = (typeof USER_STATUSES)[number];

const timestamp = z.iso.datetime({ offset: true });

const userSchema = z.object({
  id: z.string().min(1),
  email: z.string(),
  name: z.string(),
  status: z.enum(USER_STATUSES),
  is_superuser: z.boolean(),
  email_verified_at: timestamp.nullable(),
  created_at: timestamp,
  updated_at: timestamp,
});

export type User = z.infer<typeof userSchema>;

const sessionSchema = z.object({
  access_token: z.string().min(1),
  access_expires_at: timestamp,
  refresh_token: z.string().min(1),
  refresh_expires_at: timestamp,
  user: userSchema,
});

export type Session = z.infer<typeof sessionSchema>;

// parseSession returns the session in data, or null when data is not one.
export function parseSession(data: unknown): Session | null {
  const parsed = sessionSchema.safeParse(data);
  return parsed.success ? parsed.data : null;
}

export type Me = { user: User; permissions: string[] };

export type UserPage = { items: User[]; pagination: { next_cursor: string | null } };

export type UserDetail = { user: User; roles: string[] };

export type Role = { key: string; name: string; description: string; permissions: string[] };

// Permission keys of the API catalogue (api/internal/domain/permission.go).
export const PERMISSIONS = {
  usersRead: 'users.read',
  usersInvite: 'users.invite',
  usersUpdate: 'users.update',
  usersAssignRoles: 'users.assign_roles',
  rolesRead: 'roles.read',
} as const;

export type Permission = (typeof PERMISSIONS)[keyof typeof PERMISSIONS];

// Lang codes the panel itself answers with, beside the API's: NETWORK when the API cannot
// be reached, UNKNOWN when a response is not an envelope.
export const PANEL_CODES = { network: 'NETWORK', unknown: 'UNKNOWN' } as const;
