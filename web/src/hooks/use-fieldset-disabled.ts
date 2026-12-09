import { useLayoutEffect, useRef, useState } from "react";

/**
 * Whether the element sits in a disabled <fieldset>. The Base UI switch,
 * checkbox and radio are not native controls, so a fieldset does not disable
 * them by itself; the primitives use this to follow it.
 */
export function useFieldsetDisabled<T extends Element>() {
  const ref = useRef<T>(null);
  const [disabled, setDisabled] = useState(false);
  // Every render: the fieldset's own state may have changed.
  useLayoutEffect(() => setDisabled(!!ref.current?.closest("fieldset:disabled")));
  return [ref, disabled] as const;
}
