"use client";

import clsx from "clsx";
import { useState } from "react";
import { Button, Sheet } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import type { Entry } from "@/lib/types";

/** rwx grid for owner, group and others; the octal value updates live. */
export function PermissionsSheet({ entry, onClose, onSubmit }: { entry: Entry; onClose: () => void; onSubmit: (mode: string) => Promise<void> }) {
  const { m } = useI18n();
  const [mode, setMode] = useState(() => parseInt(entry.mode, 8) & 0o777);
  const [busy, setBusy] = useState(false);
  const who = [m.files.owner, m.files.group, m.files.others];
  const what = [m.files.read, m.files.write, m.files.execute];
  const octal = mode.toString(8).padStart(3, "0");

  return (
    <Sheet open onClose={onClose} title={m.files.permissions}>
      <p className="mb-4 truncate font-mono text-[13px] text-fg-faint">{entry.name}</p>
      <table className="w-full text-center text-[13px]">
        <thead>
          <tr>
            <th />
            {what.map((w) => (
              <th key={w} className="pb-2 font-semibold text-fg-faint">
                {w}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {who.map((w, row) => (
            <tr key={w}>
              <th scope="row" className="py-1.5 text-left font-semibold">
                {w}
              </th>
              {[4, 2, 1].map((bit) => {
                const mask = bit << ((2 - row) * 3);
                const on = (mode & mask) !== 0;
                return (
                  <td key={bit} className="py-1.5">
                    <button
                      type="button"
                      role="checkbox"
                      aria-checked={on}
                      aria-label={`${w}: ${what[[4, 2, 1].indexOf(bit)]}`}
                      onClick={() => setMode((x) => x ^ mask)}
                      className={clsx("tap mx-auto grid size-10 place-items-center rounded-xl text-sm font-bold", on ? "bg-primary-600 text-white" : "bg-fg/6 text-fg-ghost")}
                    >
                      {"rwx"[[4, 2, 1].indexOf(bit)]}
                    </button>
                  </td>
                );
              })}
            </tr>
          ))}
        </tbody>
      </table>
      <p className="mt-5 text-center font-mono text-3xl font-extrabold tracking-[0.3em]">{octal}</p>
      <Button
        size="lg"
        className="mt-5 w-full"
        loading={busy}
        onClick={async () => {
          setBusy(true);
          try {
            await onSubmit(octal);
          } finally {
            setBusy(false);
          }
        }}
      >
        {m.common.save}
      </Button>
    </Sheet>
  );
}
