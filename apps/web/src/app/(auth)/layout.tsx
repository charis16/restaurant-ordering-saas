import { UtensilsCrossed } from "lucide-react";

import { SessionProvider } from "@/components/auth/session-provider";

/**
 * The signed-out surface: the same `.ios-surface` scope as the merchant shell
 * and the guest QR flow, laid out from the Stitch "Merchant Login (iOS/macOS)"
 * screen — a brand mark above the auth card.
 */
export default function AuthLayout({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  return (
    <SessionProvider>
      <div className="ios-surface flex min-h-svh flex-1 flex-col items-center justify-center bg-background px-page-margin py-gutter-xl text-foreground">
        <div className="flex w-full max-w-sm flex-col items-center gap-gutter-xl">
          <div className="flex flex-col items-center gap-gutter-sm">
            <span className="flex size-11 items-center justify-center rounded-md bg-foreground text-card shadow-sm">
              <UtensilsCrossed className="size-5" aria-hidden />
            </span>
            <span className="text-title-md text-foreground">
              Restaurant Ordering
            </span>
          </div>
          {children}
        </div>
      </div>
    </SessionProvider>
  );
}
