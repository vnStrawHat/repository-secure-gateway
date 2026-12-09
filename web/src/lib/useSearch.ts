import { useState } from "react";

/**
 * Narrows a list that is loaded whole (spec 059): `text` names the strings of
 * a row that the typed words are looked for in, ignoring case. `count` is the
 * line for the list's foot.
 */
export function useSearch<T>(rows: T[] | null | undefined, text: (row: T) => (string | null | undefined)[]) {
  const [q, setQ] = useState("");
  const all = rows ?? [];
  const shown = filter(all, q, text);
  return { q, setQ, shown, count: countText(shown.length, all.length) };
}

export function filter<T>(rows: T[], q: string, text: (row: T) => (string | null | undefined)[]): T[] {
  const needle = q.trim().toLowerCase();
  return needle ? rows.filter((r) => text(r).some((s) => s?.toLowerCase().includes(needle))) : rows;
}

export const countText = (shown: number, all: number) => (shown === all ? `${all} ${all === 1 ? "row" : "rows"}` : `${shown} of ${all} rows`);
