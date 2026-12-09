import { expect, test } from "bun:test";
import type { CleanupPolicy, Repository } from "@/api/types";
import { cleanupFormats, criteriaText, daysText, policyBody, policyDraft, repoOptions } from "./model";

const policy: CleanupPolicy = {
  name: "old-npm",
  format: "npm",
  description: "Stale snapshots",
  last_downloaded_days: 90,
  published_days: null,
  path_regex: "^snapshots/",
  release_type: "prerelease",
  retain: 3,
  keep_regex: "/stable/",
  repositories: ["npm-proxy"],
};

test("daysText: days, and whole years as years", () => {
  expect(daysText(1)).toBe("1 day");
  expect(daysText(90)).toBe("90 days");
  expect(daysText(365)).toBe("1 year");
  expect(daysText(730)).toBe("2 years");
  expect(daysText(400)).toBe("400 days");
});

test("criteriaText", () => {
  expect(criteriaText({ last_downloaded_days: 90, published_days: 365, path_regex: "^snapshots/" })).toBe(
    "not downloaded for 90 days · stored more than 1 year ago · path matches ^snapshots/",
  );
  expect(criteriaText({ last_downloaded_days: null, published_days: 30, path_regex: null })).toBe("stored more than 30 days ago");
  expect(criteriaText({ last_downloaded_days: null, published_days: null, path_regex: null })).toBe("no criteria");
  expect(criteriaText({ last_downloaded_days: null, published_days: null, path_regex: null, release_type: "release", retain: 1, keep_regex: "latest$" })).toBe(
    "releases only · all but the newest version · keeps paths matching latest$",
  );
});

test("policyDraft and policyBody round-trip a stored policy", () => {
  const d = policyDraft(policy);
  expect(d.downloaded && !d.published && d.regex).toBe(true);
  expect(policyBody(d)).toEqual(policy);
  d.repositories.push("x");
  expect(policy.repositories).toEqual(["npm-proxy"]);
});

test("policyBody sends switched-off criteria as null", () => {
  const d = { ...policyDraft(), name: " p ", description: " d ", downloaded: false, published: true, publishedDays: "30", regex: true };
  expect(policyBody(d)).toEqual({
    name: "p",
    format: "maven",
    description: "d",
    last_downloaded_days: null,
    published_days: 30,
    path_regex: null, // switched on but empty
    release_type: null,
    retain: null,
    keep_regex: null,
    repositories: [],
  });
});

test("repoOptions: hosted and proxy of the format, plus attached ones", () => {
  const all: Repository[] = [
    { name: "npm-proxy", format: "npm", type: "proxy" },
    { name: "npm-public", format: "npm", type: "group" },
    { name: "maven-hosted", format: "maven", type: "hosted" },
  ];
  expect(repoOptions(all, "npm", ["npm-hidden"])).toEqual([{ value: "npm-hidden" }, { value: "npm-proxy", hint: "proxy" }]);
});

test("docker policies, without a release type", () => {
  expect(cleanupFormats.map((f) => f.key)).toContain("docker");
  expect(policyBody({ ...policyDraft(policy), format: "docker" }).release_type).toBeNull();
});
