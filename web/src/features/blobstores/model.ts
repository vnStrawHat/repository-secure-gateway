import type { BlobStore, BlobStoreBody } from "@/api/types";

const str = (v: unknown) => (typeof v === "string" ? v : "");

/** Where a store keeps its blobs: the file path, or bucket/prefix (with the endpoint when set). */
export function location(s: BlobStore): string {
  const c = s.config ?? {};
  if (s.type === "file") return str(c.path);
  const at = [str(c.bucket), str(c.prefix).replace(/^\/+/, "")].filter(Boolean).join("/");
  return str(c.endpoint) ? `${at} at ${str(c.endpoint)}` : at;
}

export type StoreDraft = {
  name: string;
  type: "file" | "s3";
  path: string;
  endpoint: string;
  region: string;
  bucket: string;
  prefix: string;
  access_key: string;
  secret_key: string;
  path_style: boolean;
};

export const storeDraft = (): StoreDraft => ({
  name: "",
  type: "file",
  path: "",
  endpoint: "",
  region: "",
  bucket: "",
  prefix: "",
  access_key: "",
  secret_key: "",
  path_style: false,
});

/** Only the keys of the chosen type, trimmed (the secret as typed). */
export function storeBody(d: StoreDraft): BlobStoreBody {
  const t = (s: string) => s.trim();
  const config: Record<string, unknown> =
    d.type === "file"
      ? { path: t(d.path) }
      : {
          endpoint: t(d.endpoint),
          region: t(d.region),
          bucket: t(d.bucket),
          prefix: t(d.prefix),
          access_key: t(d.access_key),
          secret_key: d.secret_key,
          path_style: d.path_style,
        };
  return { name: t(d.name), type: d.type, config };
}
