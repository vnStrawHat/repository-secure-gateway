import { useState } from "react";
import { putRetention } from "@/api/endpoints";
import type { RetentionSettings } from "@/api/types";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Input } from "@/components/ui/input";
import { useSave } from "@/lib/useSave";
import { CardRow, SettingRow, SettingsCard, SettingsGroup, usePageSave } from "./parts";

/** Download history retention (spec 053). Mounted once loaded. */
export function RetentionSection({ initial, canEdit }: { initial: RetentionSettings; canEdit: boolean }) {
  const [stored, setStored] = useState(String(initial.download_log_months));
  const [months, setMonths] = useState(stored);
  const { errors, failure, run } = useSave();

  usePageSave("general/retention", canEdit && months !== stored, () =>
    run(async () => {
      // An empty field would be sent as 0, which keeps everything.
      if (!/^\d+$/.test(months.trim())) {
        throw Object.assign(new Error("Download history was not saved."), { fields: { download_log_months: "A whole number, 0 to 120" } });
      }
      const next = String((await putRetention({ download_log_months: Number(months) })).download_log_months);
      setStored(next);
      setMonths(next);
    }),
  );

  return (
    <SettingsGroup title="Download history">
      <SettingsCard disabled={!canEdit}>
        {failure && (
          <CardRow>
            <Alert variant="destructive">
              <AlertDescription>{failure}</AlertDescription>
            </Alert>
          </CardRow>
        )}
        <SettingRow
          label="Months to keep"
          error={errors.download_log_months}
          description="0 keeps everything"
        >
          <Input type="number" min={0} max={120} step={1} value={months} onChange={(e) => setMonths(e.target.value)} />
        </SettingRow>
        <CardRow className="text-muted-foreground">The last download time that cleanup policies use is kept regardless.</CardRow>
      </SettingsCard>
    </SettingsGroup>
  );
}
