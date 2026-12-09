import { useState } from "react";

/**
 * Newer/Older paging over an id cursor (lists without a total): `before` is
 * the cursor of the shown page ("" = newest); the stack remembers the way back.
 * A new filter starts at the newest page: pass the filters as `key`, or key
 * the owner by them.
 */
export function useCursor(key = "") {
  const [state, setState] = useState<{ key: string; stack: string[] }>({ key, stack: [] });
  const stack = state.key === key ? state.stack : [];
  return {
    before: stack.at(-1) ?? "",
    newest: stack.length === 0,
    older: (lastId: number) => setState({ key, stack: [...stack, String(lastId)] }),
    newer: () => setState({ key, stack: stack.slice(0, -1) }),
  };
}
