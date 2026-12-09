import { useState, type ReactNode } from "react";
import { Field } from "@/components/Field";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { cleanPaths, matchingPattern, pathExamplesText } from "./model";

/**
 * Path patterns, one per line, and a box to try a request path against them:
 * a repo privilege's paths (empty grants the whole repository) or a shared
 * content scope's (spec 037, at least one).
 */
export function PathsField({
  format,
  lines,
  error,
  empty,
  help,
  onChange,
}: {
  format: string;
  lines: string[];
  error?: string;
  /** The verdict when there are no patterns. */
  empty: string;
  help: ReactNode;
  onChange: (lines: string[]) => void;
}) {
  const [probe, setProbe] = useState("");
  const patterns = cleanPaths(lines);
  const examples = pathExamplesText(format);
  const hit = matchingPattern(patterns, probe.trim());
  let verdict = "";
  if (probe.trim()) {
    if (patterns.length === 0) verdict = empty;
    else if (hit) verdict = `Matches ${hit}`;
    else verdict = probe.trim().startsWith("/") ? "No match" : "No match: request paths start with /";
  }
  return (
    <>
      <Field
        label="Paths"
        error={error}
        help={
          <>
            {help} * matches within one segment, ** across segments. Examples: <span className="font-mono">{examples}</span>
          </>
        }
      >
        <Textarea
          rows={3}
          spellCheck={false}
          className="font-mono text-xs"
          value={lines.join("\n")}
          onChange={(e) => onChange(e.target.value.split("\n"))}
        />
      </Field>
      <Field label="Test a path" help={verdict ? <span aria-live="polite">{verdict}</span> : "A request path, e.g. /com/acme/lib/1.0/lib-1.0.jar"}>
        <Input autoComplete="off" spellCheck={false} className="font-mono" value={probe} onChange={(e) => setProbe(e.target.value)} />
      </Field>
    </>
  );
}
