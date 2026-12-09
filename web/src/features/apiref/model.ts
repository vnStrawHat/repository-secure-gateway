// Reads the OpenAPI document (internal/api/openapi.json) into a browsable list.
// The document is read defensively: unknown shapes give empty strings, never errors.

type Obj = Record<string, unknown>;
const obj = (v: unknown): Obj => (v && typeof v === "object" && !Array.isArray(v) ? (v as Obj) : {});
const str = (v: unknown) => (typeof v === "string" ? v : "");

export type Param = { name: string; in: string; required: boolean; type: string; description: string };
export type Response = { status: string; description: string; schema: string };
export type Operation = {
  method: string;
  path: string;
  summary: string;
  params: Param[];
  request: string;
  responses: Response[];
};
export type Group = { name: string; ops: Operation[] };

const methods = ["get", "post", "put", "patch", "delete", "head", "options"];

/** A schema as a short name: a $ref's last segment, `X[]` for arrays, the type(s) otherwise. */
export function schemaName(s: unknown): string {
  const o = obj(s);
  if (str(o.$ref)) return str(o.$ref).split("/").pop()!;
  if (o.type === "array") return `${schemaName(o.items) || "any"}[]`;
  if (Array.isArray(o.type)) return o.type.join(" | ");
  if (str(o.type)) return str(o.type);
  return "";
}

/** The schema of a request body or response: its JSON content, or the name of a referenced response. */
function bodySchema(b: unknown): string {
  const o = obj(b);
  if (str(o.$ref)) return str(o.$ref).split("/").pop()!;
  const content = obj(o.content);
  const first = content["application/json"] ?? Object.values(content)[0];
  return schemaName(obj(first).schema);
}

function param(p: unknown): Param {
  const o = obj(p);
  return {
    name: str(o.name),
    in: str(o.in),
    required: o.required === true,
    type: schemaName(o.schema),
    description: str(o.description),
  };
}

/** The group of a path: its first segment after /api/v1/. */
export function groupOf(path: string): string {
  return path.replace(/^\/api\/v1\/?/, "").split("/")[0] || "api";
}

/** Operations grouped by the first path segment (groups sorted, operations in document order). */
export function operations(doc: unknown): Group[] {
  const groups = new Map<string, Operation[]>();
  for (const [path, item] of Object.entries(obj(obj(doc).paths))) {
    const shared = Array.isArray(obj(item).parameters) ? (obj(item).parameters as unknown[]).map(param) : [];
    for (const method of methods) {
      const op = obj(item)[method];
      if (!op) continue;
      const o = obj(op);
      const own = Array.isArray(o.parameters) ? (o.parameters as unknown[]).map(param) : [];
      // Operation parameters override path-level ones with the same name and location.
      const params = [...shared.filter((s) => !own.some((p) => p.name === s.name && p.in === s.in)), ...own];
      const responses = Object.entries(obj(o.responses)).map(([status, r]) => ({
        status,
        description: str(obj(r).description),
        schema: bodySchema(r),
      }));
      const g = groupOf(path);
      groups.set(g, [
        ...(groups.get(g) ?? []),
        { method: method.toUpperCase(), path, summary: str(o.summary), params, request: o.requestBody ? bodySchema(o.requestBody) : "", responses },
      ]);
    }
  }
  return [...groups].sort(([a], [b]) => a.localeCompare(b)).map(([name, ops]) => ({ name, ops }));
}
