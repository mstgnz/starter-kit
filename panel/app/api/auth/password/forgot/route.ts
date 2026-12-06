import type { NextRequest } from 'next/server';
import { forwardPost } from '@/lib/api/forward';
import { relay } from '@/lib/api/route-response';

// POST /api/auth/password/forgot asks for a reset link: {email}. The API answers 202
// whether or not the address has an account.
export async function POST(request: NextRequest) {
  const forwarded = await forwardPost(request, '/v1/auth/password/forgot');
  return 'response' in forwarded ? forwarded.response : relay(forwarded.reply);
}
