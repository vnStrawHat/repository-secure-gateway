import { expect, test } from "bun:test";
import { alertLinkText, alertView, blockedComponent, landingPath, share } from "./model";

test("landingPath", () => {
  expect(landingPath((p) => p === "policy:read")).toBe("/overview");
  expect(landingPath(() => false)).toBe("/repositories");
});

test("alertView and alertLinkText", () => {
  expect(alertView("critical")).toEqual({ tone: "severe", label: "Critical" });
  expect(alertView("warning")).toEqual({ tone: "warning", label: "Warning" });
  expect(alertLinkText("intel")).toBe("Open intel sources");
  expect(alertLinkText("other")).toBe("Open");
});

test("blockedComponent", () => {
  expect(blockedComponent("npm-group", "npm:@demo/colorkit@2.4.1")).toEqual({
    label: "@demo/colorkit 2.4.1",
    link: "/repositories/npm-group/components?namespace=%40demo&name=colorkit&version=2.4.1",
  });
  expect(blockedComponent("npm-group", "npm:left-pad@1.3.0")?.link).toBe(
    "/repositories/npm-group/components?name=left-pad&version=1.3.0",
  );
  expect(blockedComponent("maven-proxy", "maven:org.example/lib@1.0")).toEqual({
    label: "org.example:lib 1.0",
    link: "/repositories/maven-proxy/components?namespace=org.example&name=lib&version=1.0",
  });
  expect(blockedComponent("go-proxy", "go:example.com/a/b@v1.2.0")).toEqual({
    label: "example.com/a/b v1.2.0",
    link: "/repositories/go-proxy/components?name=example.com%2Fa%2Fb&version=v1.2.0",
  });
  expect(blockedComponent("", "npm:left-pad@1.3.0")).toBeNull();
  expect(blockedComponent("r", "junk")).toBeNull();
  expect(blockedComponent("r", "npm:@demo/colorkit")).toBeNull();
  expect(blockedComponent("r", "npm:left-pad@")).toBeNull();
});

test("share is a whole percentage; a non-zero count is never 0%", () => {
  expect(share(0, 0)).toBe("—");
  expect(share(0, 200)).toBe("0%");
  expect(share(1, 1000)).toBe("<1%");
  expect(share(50, 200)).toBe("25%");
});
