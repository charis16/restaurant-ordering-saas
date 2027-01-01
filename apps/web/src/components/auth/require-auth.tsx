"use client";

import { useEffect } from "react";
import { useRouter } from "next/navigation";
import { LoaderCircle } from "lucide-react";

import { useSession } from "./session-provider";

/**
 * Client-side gate for the merchant dashboard.
 *
 * This is a UX guard only. Authorization is enforced by the Go API on every
 * request, which is the real security boundary.
 */
export function RequireAuth({ children }: { children: React.ReactNode }) {
  const { status, user, memberships } = useSession();
  const router = useRouter();

  useEffect(() => {
    if (status === "anonymous") {
      router.replace("/login");
      return;
    }
    // A Platform Admin holds no tenant membership: send it to the platform
    // dashboard instead of an empty merchant one (SECURITY.md §3).
    if (
      status === "authenticated" &&
      user?.isPlatformAdmin &&
      memberships.length === 0
    ) {
      router.replace("/platform");
    }
  }, [status, user, memberships, router]);

  if (status === "authenticated") return <>{children}</>;

  return (
    <div
      role="status"
      className="flex min-h-svh flex-1 flex-col items-center justify-center gap-3 text-sm text-muted-foreground"
    >
      <LoaderCircle className="size-5 animate-spin" aria-hidden />
      {status === "loading"
        ? "Memeriksa sesi…"
        : "Sesi berakhir, mengalihkan ke halaman masuk…"}
    </div>
  );
}
