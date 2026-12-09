import { useState } from "react";
import type { ApiError, FieldErrors } from "@/api/client";

/**
 * Form submit state: `run` clears the last outcome, awaits the save and keeps
 * the error message (422 field errors go to `errors`, shown next to fields;
 * the message, e.g. a 409 refusal, to `failure`). Resolves true on success.
 */
export function useSave() {
  const [errors, setErrors] = useState<FieldErrors>({});
  const [failure, setFailure] = useState("");
  const [busy, setBusy] = useState(false);

  async function run(save: () => Promise<unknown>): Promise<boolean> {
    setBusy(true);
    setFailure("");
    setErrors({});
    try {
      await save();
      return true;
    } catch (err) {
      setFailure((err as ApiError).message);
      setErrors((err as ApiError).fields ?? {});
      return false;
    } finally {
      setBusy(false);
    }
  }

  return { errors, failure, busy, run };
}
