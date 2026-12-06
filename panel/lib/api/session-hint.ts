// The proxy sets this header to "soon" on an answer whose access token has under a minute
// left; the browser then refreshes before the next call needs it.
export const REFRESH_HINT_HEADER = 'x-session-refresh';
