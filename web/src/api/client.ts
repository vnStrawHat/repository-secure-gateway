// Fetch wrapper for /api/v1. Errors follow {"error":{code,message,fields}}.

export type FieldErrors = Record<string, string>;

export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
    public fields: FieldErrors = {},
  ) {
    super(message);
  }
}

let unauthorized = () => {};

/** Called on a 401 from any request except sign-in and /me. */
export function onUnauthorized(f: () => void) {
  unauthorized = f;
}

// An empty success body (204, or a 202 without content) reads as undefined.
function parse<T>(text: string): T {
  return (text ? JSON.parse(text) : undefined) as T;
}

function failure(path: string, status: number, statusText: string, text: string): ApiError {
  let e: { code?: string; message?: string; fields?: FieldErrors } = {};
  try {
    e = JSON.parse(text).error ?? {};
  } catch {
    // not JSON (proxy error page, network gateway): keep the status text
  }
  if (status === 401 && path !== "/api/v1/session" && path !== "/api/v1/me") unauthorized();
  return new ApiError(status, e.code ?? "internal", e.message ?? `${status} ${statusText}`, e.fields ?? {});
}

export async function api<T = void>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    credentials: "same-origin",
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const text = await res.text();
  if (res.ok) return parse<T>(text);
  throw failure(path, res.status, res.statusText, text);
}

/**
 * POSTs a file as the raw request body. XMLHttpRequest, not fetch: only it
 * reports upload progress (onProgress gets a fraction 0..1).
 */
export function upload<T>(path: string, file: Blob, contentType: string, onProgress: (f: number) => void): Promise<T> {
  return new Promise((resolve, reject) => {
    const x = new XMLHttpRequest();
    x.open("POST", path);
    x.setRequestHeader("Content-Type", contentType);
    x.upload.onprogress = (e) => e.lengthComputable && onProgress(e.loaded / e.total);
    x.onload = () => {
      if (x.status < 200 || x.status >= 300) return reject(failure(path, x.status, x.statusText, x.responseText));
      try {
        resolve(parse<T>(x.responseText));
      } catch {
        reject(new ApiError(x.status, "internal", "The server sent an unreadable response."));
      }
    };
    x.onerror = () => reject(new ApiError(0, "network", "The upload failed: the connection to the server was lost."));
    x.onabort = () => reject(new ApiError(0, "aborted", "The upload was cancelled."));
    x.send(file);
  });
}
