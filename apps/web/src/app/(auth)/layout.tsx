import { UtensilsCrossed } from "lucide-react";

import { SessionProvider } from "@/components/auth/session-provider";

export default function AuthLayout({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  return (
    <SessionProvider>
      <div className="flex min-h-svh flex-1 flex-col items-center justify-center bg-muted/40 px-4 py-10">
        <div className="flex w-full max-w-sm flex-col gap-6">
          <div className="flex flex-col items-center gap-2 text-center">
            <span className="flex size-9 items-center justify-center rounded-lg bg-primary text-primary-foreground">
              <UtensilsCrossed className="size-4" aria-hidden />
            </span>
            <span className="text-sm font-medium">Restaurant Ordering</span>
          </div>
          {children}
        </div>
      </div>
    </SessionProvider>
  );
}
