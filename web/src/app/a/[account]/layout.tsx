import { AccountShell } from "@/components/shell/AccountShell";

export default async function Layout({ children, params }: { children: React.ReactNode; params: Promise<{ account: string }> }) {
  const { account } = await params;
  return <AccountShell id={account}>{children}</AccountShell>;
}
