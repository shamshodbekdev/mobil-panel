"use client";

import { useState } from "react";
import { Button, Field, PasswordInput, Sheet } from "@/components/ui";
import { passwordProblem } from "@/lib/format";
import { useI18n } from "@/lib/i18n";

export function PasswordSheet({ title, subtitle, onClose, onSubmit }: { title: string; subtitle: string; onClose: () => void; onSubmit: (pw: string) => Promise<{ ok: boolean }> }) {
  const { m } = useI18n();
  const [pw, setPw] = useState("");
  const [busy, setBusy] = useState(false);
  return (
    <Sheet open onClose={onClose} title={title}>
      <p className="mb-4 truncate font-mono text-[13px] text-fg-faint">{subtitle}</p>
      <form
        className="space-y-5"
        onSubmit={async (e) => {
          e.preventDefault();
          setBusy(true);
          const r = await onSubmit(pw);
          setBusy(false);
          if (r.ok) onClose();
        }}
      >
        <Field label={m.common.password}>{(id, d) => <PasswordInput id={id} describedBy={d} value={pw} onChange={setPw} />}</Field>
        <Button type="submit" size="lg" className="w-full" loading={busy} disabled={!!passwordProblem(pw)}>
          {m.common.save}
        </Button>
      </form>
    </Sheet>
  );
}

