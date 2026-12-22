import { RequireAuth } from "@/components/auth/require-auth";
import { SessionProvider } from "@/components/auth/session-provider";
import { AppShell } from "@/components/dashboard/app-shell";

/**
 * Merchant dashboard boundary. Everything under this route group requires a
 * dashboard session; customer pages live in the `(customer)` group and never
 * mount any of this.
 */
export default function MerchantLayout({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  return (
    <SessionProvider>
      <RequireAuth>
        <AppShell>{children}</AppShell>
      </RequireAuth>
    </SessionProvider>
  );
}
