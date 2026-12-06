const SAFE_METHODS = new Set(['GET', 'HEAD']);

// sameOriginRequest reports whether a request may act with the session cookies. A method
// that changes state needs the browser's own proof that the page that sent it is ours:
// Sec-Fetch-Site same-origin and an Origin equal to the panel's. A read is refused only
// when the browser says another site sent it.
export function sameOriginRequest(method: string, headers: Headers, panelOrigin: string): boolean {
  const site = headers.get('sec-fetch-site');
  if (SAFE_METHODS.has(method.toUpperCase())) {
    return site === null || site === 'same-origin';
  }
  return site === 'same-origin' && headers.get('origin') === panelOrigin;
}
