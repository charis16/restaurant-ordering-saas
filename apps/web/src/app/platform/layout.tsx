import { SessionProvider } from "@/components/auth/session-provider";
import { PlatformShell } from "@/components/platform/platform-shell";
import { RequirePlatformAdmin } from "@/components/platform/require-platform-admin";

/**
 * Platform Admin boundary. Everything under `/platform` requires a
 * platform-scope session; merchant pages live in the `(merchant)` group and
 * never mount any of this (SECURITY.md §3).
 */
export default function PlatformLayout({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  return (
    <SessionProvider>
      <RequirePlatformAdmin>
        <PlatformShell>{children}</PlatformShell>
      </RequirePlatformAdmin>
    </SessionProvider>
  );
}
