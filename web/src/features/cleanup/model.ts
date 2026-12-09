import type { CleanupPolicy, Format, Repository } from "@/api/types";
import type { CheckOption } from "@/components/CheckList";
import { options } from "@/features/access/model";
import { formats } from "@/features/repositories/model";

/** Every format; Docker tags since spec 036. */
export const cleanupFormats = formats;

/** Formats whose versions can be pre-releases (release_type applies). */
export const hasReleases = (f: string) => f !== "docker" && f !== "raw" && f !== "apk" && f !== "apt" && f !== "yum";

/** "1 day", "90 days", "1 year", "2 years" (whole years only). */
export function daysText(n: number): string {
  if (n % 365 === 0) return n === 365 ? "1 year" : `${n / 365} years`;
  return n === 1 ? "1 day" : `${n} days`;
}

type Criteria = Pick<CleanupPolicy, "last_downloaded_days" | "published_days" | "path_regex"> &
  Partial<Pick<CleanupPolicy, "release_type" | "retain" | "keep_regex">>;

/** The criteria in words, e.g. "not downloaded for 90 days · stored more than 1 year ago · path matches ^snapshots/". */
export function criteriaText(p: Criteria): string {
  const parts: string[] = [];
  if (p.last_downloaded_days != null) parts.push(`not downloaded for ${daysText(p.last_downloaded_days)}`);
  if (p.published_days != null) parts.push(`stored more than ${daysText(p.published_days)} ago`);
  if (p.path_regex) parts.push(`path matches ${p.path_regex}`);
  if (p.release_type) parts.push(p.release_type === "prerelease" ? "pre-releases only" : "releases only");
  if (p.retain != null) parts.push(p.retain === 1 ? "all but the newest version" : `all but the newest ${p.retain} versions`);
  const text = parts.join(" · ") || "no criteria";
  return p.keep_regex ? `${text} · keeps paths matching ${p.keep_regex}` : text;
}

/** The form's state: each criterion has its switch, and its value is kept while switched off. */
export type PolicyDraft = {
  name: string;
  format: Format;
  description: string;
  repositories: string[];
  downloaded: boolean;
  downloadedDays: string;
  published: boolean;
  publishedDays: string;
  regex: boolean;
  pathRegex: string;
  releaseType: "" | "prerelease" | "release";
  retainOn: boolean;
  retain: string;
  keepOn: boolean;
  keepRegex: string;
};

export function policyDraft(p?: CleanupPolicy): PolicyDraft {
  return {
    name: p?.name ?? "",
    format: p?.format ?? "maven",
    description: p?.description ?? "",
    repositories: [...(p?.repositories ?? [])],
    downloaded: p ? p.last_downloaded_days != null : true,
    downloadedDays: String(p?.last_downloaded_days ?? 90),
    published: p?.published_days != null,
    publishedDays: String(p?.published_days ?? 365),
    regex: !!p?.path_regex,
    pathRegex: p?.path_regex ?? "",
    releaseType: p?.release_type ?? "",
    retainOn: p?.retain != null,
    retain: String(p?.retain ?? 5),
    keepOn: !!p?.keep_regex,
    keepRegex: p?.keep_regex ?? "",
  };
}

/** Switched-off criteria are sent as null; the regex is sent as typed (POSIX, checked by the server). */
export function policyBody(d: PolicyDraft): CleanupPolicy {
  return {
    name: d.name.trim(),
    format: d.format,
    description: d.description.trim(),
    last_downloaded_days: d.downloaded ? Number(d.downloadedDays) : null,
    published_days: d.published ? Number(d.publishedDays) : null,
    path_regex: d.regex && d.pathRegex ? d.pathRegex : null,
    release_type: hasReleases(d.format) && d.releaseType ? d.releaseType : null,
    retain: d.retainOn ? Number(d.retain) : null,
    keep_regex: d.keepOn && d.keepRegex ? d.keepRegex : null,
    repositories: d.repositories,
  };
}

/**
 * Repositories a policy of this format can be attached to (hosted and proxy),
 * plus the attached ones, so a save never drops one the list does not show.
 */
export function repoOptions(all: Repository[], format: string, selected: string[]): CheckOption[] {
  const known = all.filter((r) => r.format === format && r.type !== "group").map((r) => ({ name: r.name, description: r.type }));
  return options(known, selected);
}
