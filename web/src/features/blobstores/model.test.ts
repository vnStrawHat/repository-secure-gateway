import { expect, test } from "bun:test";
import { location, storeBody, storeDraft } from "./model";

test("location", () => {
  expect(location({ name: "a", type: "file", config: { path: "/data/blobs" } })).toBe("/data/blobs");
  expect(location({ name: "b", type: "s3", config: { bucket: "bk", prefix: "/rsg" } })).toBe("bk/rsg");
  expect(location({ name: "c", type: "s3", config: { bucket: "bk", prefix: "", endpoint: "http://s3:9000" } })).toBe(
    "bk at http://s3:9000",
  );
  expect(location({ name: "d", type: "file" })).toBe("");
});

test("storeBody sends only the keys of its type", () => {
  const d = { ...storeDraft(), name: " main ", path: " /x ", bucket: "ignored" };
  expect(storeBody(d)).toEqual({ name: "main", type: "file", config: { path: "/x" } });
  const s = storeBody({ ...d, type: "s3", bucket: " bk ", secret_key: " s ", path_style: true });
  expect(s.config).toEqual({
    endpoint: "",
    region: "",
    bucket: "bk",
    prefix: "",
    access_key: "",
    secret_key: " s ",
    path_style: true,
  });
});
