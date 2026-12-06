import { cache } from 'react';
import { serverGet } from '@/lib/api/server';
import type { Me } from '@/lib/api/types';

// getMe loads the caller and their permissions once per request, however many layouts and
// pages ask.
export const getMe = cache((): Promise<Me> => serverGet<Me>('/v1/me'));
