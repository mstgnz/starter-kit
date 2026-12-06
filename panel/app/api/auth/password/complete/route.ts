import type { NextRequest } from 'next/server';
import { forwardPost } from '@/lib/api/forward';
import { relay } from '@/lib/api/route-response';

// POST /api/auth/password/complete sets a password from an invite or reset link:
// {token, password}. It signs nobody in; the page sends the user to sign in.
export async function POST(request: NextRequest) {
  const forwarded = await forwardPost(request, '/v1/auth/password/complete');
  return 'response' in forwarded ? forwarded.response : relay(forwarded.reply);
}
