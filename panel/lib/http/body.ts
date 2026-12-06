// The API caps a JSON body at 1 MiB (api/internal/platform/response.MaxBodyBytes); the
// panel refuses a larger one before it forwards anything.
export const MAX_BODY_BYTES = 1 << 20;

export type CappedBody = { ok: true; body: Uint8Array<ArrayBuffer> } | { ok: false };

// readCapped reads the whole body of request, or reports that it is larger than max
// without reading past max.
export async function readCapped(request: Request, max: number = MAX_BODY_BYTES): Promise<CappedBody> {
  const declared = request.headers.get('content-length');
  if (declared !== null && Number(declared) > max) return { ok: false };
  if (request.body === null) return { ok: true, body: new Uint8Array(0) };

  const reader = request.body.getReader();
  const chunks: Uint8Array[] = [];
  let size = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    size += value.byteLength;
    if (size > max) {
      await reader.cancel();
      return { ok: false };
    }
    chunks.push(value);
  }
  const body = new Uint8Array(size);
  let offset = 0;
  for (const chunk of chunks) {
    body.set(chunk, offset);
    offset += chunk.byteLength;
  }
  return { ok: true, body };
}
