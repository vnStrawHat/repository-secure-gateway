/** A datetime-local value ("2026-12-02T09:30", browser time) as RFC 3339 UTC; "" when empty or invalid. */
export function rfc3339(local: string): string {
  if (!local) return "";
  const d = new Date(local);
  return isNaN(d.getTime()) ? "" : d.toISOString();
}

/** Audit details as indented JSON; "" when there are none. */
export function detailsText(details: unknown): string {
  if (details == null) return "";
  if (typeof details === "object" && Object.keys(details).length === 0) return "";
  return JSON.stringify(details, null, 2);
}
