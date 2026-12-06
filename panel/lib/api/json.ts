// encodeJSON serializes value as a request body for callUpstream.
export function encodeJSON(value: unknown): Uint8Array<ArrayBuffer> {
  return new TextEncoder().encode(JSON.stringify(value));
}
