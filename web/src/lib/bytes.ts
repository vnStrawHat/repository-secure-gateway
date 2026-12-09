const units = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];

/** A byte count for people: 1023 B, 1.5 KiB, 12 MiB (one decimal below 10). */
export function bytes(n: number | null | undefined): string {
  if (n == null) return "—";
  let v = n;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${i && v < 10 ? v.toFixed(1) : Math.round(v)} ${units[i]}`;
}
