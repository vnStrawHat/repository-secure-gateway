export const pageSize = 50;

/** The server's minimum query length. */
export const minQuery = 2;

/** A full sha256 (64 hex): the server then finds files by checksum. */
export const isSha256 = (q: string) => /^[0-9a-f]{64}$/i.test(q.trim());

/** The 1-based page from the URL; anything else is page 1. */
export const pageOf = (v: string | null) => Math.max(1, Math.floor(Number(v)) || 1);

/** "1–50 of 312" for a page holding `shown` rows. */
export function rangeText(page: number, shown: number, total: number): string {
  const from = (page - 1) * pageSize;
  return shown ? `${from + 1}–${from + shown} of ${total.toLocaleString("en-US")}` : `0 of ${total.toLocaleString("en-US")}`;
}

/** The search screen's URL for a query (top bar, links). */
export function searchLink(q: string): string {
  return `/search?${new URLSearchParams({ q: q.trim() })}`;
}
