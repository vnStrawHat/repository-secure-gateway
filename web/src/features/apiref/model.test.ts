import { expect, test } from "bun:test";
import { groupOf, operations, schemaName } from "./model";

test("schemaName", () => {
  expect(schemaName({ $ref: "#/components/schemas/Job" })).toBe("Job");
  expect(schemaName({ type: "array", items: { $ref: "#/components/schemas/Job" } })).toBe("Job[]");
  expect(schemaName({ type: ["string", "null"] })).toBe("string | null");
  expect(schemaName({ type: "integer" })).toBe("integer");
  expect(schemaName(undefined)).toBe("");
});

test("groupOf", () => {
  expect(groupOf("/api/v1/repositories/{name}/tree")).toBe("repositories");
  expect(groupOf("/api/v1/me")).toBe("me");
  expect(groupOf("/api/v1/")).toBe("api");
});

test("operations merges path-level parameters and resolves response refs", () => {
  const doc = {
    paths: {
      "/api/v1/tasks/{name}/run": {
        parameters: [
          { name: "name", in: "path", required: true, schema: { type: "string" } },
          { name: "dry", in: "query", schema: { type: "boolean" } },
        ],
        post: {
          summary: "Run now",
          parameters: [{ name: "dry", in: "query", required: true, schema: { type: "string" } }],
          requestBody: { content: { "application/json": { schema: { $ref: "#/components/schemas/Body" } } } },
          responses: {
            "202": { description: "Queued", content: { "application/json": { schema: { type: "object" } } } },
            "409": { $ref: "#/components/responses/Error" },
          },
        },
      },
      "/api/v1/audit": { get: { summary: "Audit", responses: { "200": { description: "ok" } } } },
    },
  };
  const g = operations(doc);
  expect(g.map((x) => x.name)).toEqual(["audit", "tasks"]);
  const op = g[1].ops[0];
  expect(op.method).toBe("POST");
  expect(op.params).toEqual([
    { name: "name", in: "path", required: true, type: "string", description: "" },
    { name: "dry", in: "query", required: true, type: "string", description: "" },
  ]);
  expect(op.request).toBe("Body");
  expect(op.responses).toEqual([
    { status: "202", description: "Queued", schema: "object" },
    { status: "409", description: "", schema: "Error" },
  ]);
  expect(operations(null)).toEqual([]);
});
