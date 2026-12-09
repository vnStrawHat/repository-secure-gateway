import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router";
import { ApiError } from "@/api/client";
import { createRepo } from "@/api/endpoints";
import type { Format, RepoType, Repository } from "@/api/types";
import { FormSheet } from "@/components/FormSheet";
import { StatusBadge } from "@/components/StatusBadge";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { ClientSetup } from "./ClientSetup";
import { DraftFields } from "./DraftFields";
import { Summary } from "./Summary";
import { canHost, formats, localErrors, newDraft, repoLink, toBody, types } from "./model";

const steps = ["Format", "Type", "Settings", "Review", "Client setup"];

/** Creates a repository in five steps, from the Repositories list. Mounted only while open. */
export function CreateSheet({ onClose, onCreated }: { onClose: () => void; onCreated: () => void }) {
  const navigate = useNavigate();
  const [step, setStep] = useState(0);
  const [format, setFormat] = useState<Format>("npm");
  const [type, setType] = useState<RepoType>("proxy");
  const [draft, setDraft] = useState<Repository>(() => newDraft("npm", "proxy", "file-default"));
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [failure, setFailure] = useState("");
  const [busy, setBusy] = useState(false);

  function toSettings() {
    // A new format or type starts a fresh draft; the name is kept.
    if (draft.format !== format || draft.type !== type) {
      setDraft({ ...newDraft(format, type, draft.blob_store || "file-default"), name: draft.name });
    }
    setStep(2);
  }

  function toReview() {
    const e = localErrors(draft);
    setErrors(e);
    if (Object.keys(e).length === 0) setStep(3);
  }

  async function create() {
    setBusy(true);
    setFailure("");
    try {
      await createRepo(toBody(draft));
      onCreated();
      setStep(4);
    } catch (err) {
      const e = err as ApiError;
      setFailure(e.message);
      if (e.fields && Object.keys(e.fields).length) {
        setErrors(e.fields);
        setStep(2);
      }
    } finally {
      setBusy(false);
    }
  }

  function restart() {
    setDraft(newDraft(format, type, draft.blob_store || "file-default"));
    setErrors({});
    setFailure("");
    setStep(0);
  }

  // Every step starts at its top: the steps share the sheet's one scrolling part.
  const top = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (top.current?.parentElement) top.current.parentElement.scrollTop = 0;
  }, [step]);

  // The submit button is the step's way forward.
  // The new repository's sheet takes this one's place.
  const open = () => {
    onClose();
    navigate(repoLink(draft.name));
  };
  const forward = [() => setStep(1), toSettings, toReview, create, open][step];
  const label = formats.find((f) => f.key === format)?.label;
  return (
    <FormSheet
      wide
      title="Create repository"
      description={`Step ${step + 1} of ${steps.length} · ${steps[step]}`}
      submit={step < 3 ? "Next" : step === 3 ? "Create repository" : "Open repository"}
      busy={busy}
      failure={failure}
      onSubmit={forward}
      onClose={onClose}
      cancel={step === 4 ? "Close" : "Cancel"}
      extra={
        step === 4 ? (
          <Button variant="outline" onClick={restart}>
            Create another
          </Button>
        ) : (
          step > 0 && (
            <Button variant="outline" onClick={() => setStep(step - 1)}>
              Back
            </Button>
          )
        )
      }
    >
      <div ref={top} className="flex flex-col gap-4">
        {step === 0 && (
          <>
            <h3 className="text-sm font-medium">Choose a format</h3>
            <div className="grid grid-cols-2 gap-3 sm:grid-cols-3">
              {formats.map((f) => (
                <Pick
                  key={f.key}
                  label={f.label}
                  desc={f.desc}
                  on={format === f.key}
                  pick={() => {
                    setFormat(f.key);
                    if (!canHost(f.key) && type === "hosted") setType("proxy");
                  }}
                />
              ))}
            </div>
          </>
        )}
        {step === 1 && (
          <>
            <h3 className="text-sm font-medium">Choose a type for {label}</h3>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
              {types.map((t) => {
                const off = t.key === "hosted" && !canHost(format);
                return (
                  <Pick
                    key={t.key}
                    label={t.label}
                    desc={off ? "Not available for this format." : t.desc}
                    on={type === t.key}
                    disabled={off}
                    pick={() => setType(t.key)}
                  />
                );
              })}
            </div>
          </>
        )}
        {step === 2 && <DraftFields draft={draft} onChange={setDraft} errors={errors} />}
        {step === 3 && (
          <div className="overflow-hidden rounded-lg border">
            <Summary repo={draft} title="Review" />
          </div>
        )}
        {step === 4 && (
          <>
            <div className="flex flex-col items-start gap-2">
              <StatusBadge tone="positive" label="Created" />
              <h3 className="text-base font-medium">
                <span className="font-mono">{draft.name}</span> is ready
              </h3>
            </div>
            <div className="overflow-hidden rounded-lg border">
              <ClientSetup repo={draft} />
            </div>
          </>
        )}
      </div>
    </FormSheet>
  );
}

function Pick(props: { label: string; desc: string; on: boolean; disabled?: boolean; pick: () => void }) {
  return (
    <button
      type="button"
      aria-pressed={props.on}
      disabled={props.disabled}
      onClick={props.pick}
      className={cn(
        "flex min-h-24 flex-col items-start gap-1.5 rounded-lg border p-4 text-left outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50",
        props.on ? "border-primary/40 bg-(--primary-ink,var(--primary))/10 text-(--primary-ink,var(--primary))" : "hover:bg-muted",
        props.disabled && "cursor-not-allowed opacity-45 hover:bg-transparent",
      )}
    >
      <span className="text-sm font-medium">{props.label}</span>
      <span className="text-sm text-muted-foreground">{props.desc}</span>
    </button>
  );
}
