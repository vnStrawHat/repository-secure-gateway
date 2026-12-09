// Dates are shown as YYYY-MM-DD in the browser's time zone.
export function day(iso: string | null | undefined, empty = "—"): string {
  if (!iso) return empty;
  const d = new Date(iso);
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

/** YYYY-MM-DD HH:MM in the browser's time zone. */
export function stamp(iso: string | null | undefined, empty = "—"): string {
  if (!iso) return empty;
  const d = new Date(iso);
  const p = (n: number) => String(n).padStart(2, "0");
  return `${day(iso)} ${p(d.getHours())}:${p(d.getMinutes())}`;
}

/** Relative time such as "5 min ago", "3 h ago", "2 d ago"; future times (clock skew) read "just now". */
export function ago(iso: string | null | undefined, now = Date.now(), empty = "—"): string {
  if (!iso) return empty;
  const min = Math.floor((now - new Date(iso).getTime()) / 60_000);
  if (min < 1) return "just now";
  if (min < 60) return `${min} min ago`;
  if (min < 48 * 60) return `${Math.floor(min / 60)} h ago`;
  return `${Math.floor(min / 1440)} d ago`;
}

export function isPast(iso: string | null | undefined): boolean {
  return !!iso && new Date(iso).getTime() < Date.now();
}
