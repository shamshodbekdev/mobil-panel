"use client";

import { createContext, useContext } from "react";
import type { Account, Usage } from "@/lib/types";

export interface AccountCtx {
  account: Account;
  usage: Usage[] | null;
  /** /api/panel/v1/accounts/{id} */
  panel: string;
  /** /api/insights/v1/accounts/{id} */
  insights: string;
  /** suspended accounts are browsable, but every change is refused */
  readOnly: boolean;
  reload: () => Promise<void>;
}

export const AccountContext = createContext<AccountCtx | null>(null);

export function useAccount(): AccountCtx {
  const ctx = useContext(AccountContext);
  if (!ctx) throw new Error("useAccount outside an account");
  return ctx;
}
