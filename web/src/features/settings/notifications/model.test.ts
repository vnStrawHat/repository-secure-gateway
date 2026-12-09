import { expect, test } from "bun:test";
import { channelBody, channelDraft, newSecret } from "./model";

test("channel draft round trip", () => {
  const stored = {
    name: "ci",
    kind: "webhook" as const,
    enabled: true,
    url: "https://x/h",
    secret_set: true,
    recipients: null,
    events: ["content.upload", "repository.*"],
  };
  const d = channelDraft(stored);
  expect(d.events).toEqual(["content.upload"]);
  expect(d.other).toBe("repository.*");
  expect(channelBody(d)).toEqual({
    name: "ci",
    kind: "webhook",
    enabled: true,
    events: ["content.upload", "repository.*"],
    url: "https://x/h",
    recipients: [],
  });
  expect(channelBody({ ...d, secret: "s" }).secret).toBe("s");
  const mail = channelBody({
    ...d,
    kind: "email",
    recipients: " a@x \n\nb@y, c@z",
    secret: "s",
  });
  expect(mail).toEqual({
    name: "ci",
    kind: "email",
    enabled: true,
    events: ["content.upload", "repository.*"],
    url: "",
    recipients: ["a@x", "b@y", "c@z"],
  });
});

test("newSecret", () => {
  const s = newSecret();
  expect(s).toMatch(/^[A-Za-z0-9_-]{32}$/);
  expect(newSecret()).not.toBe(s);
});
