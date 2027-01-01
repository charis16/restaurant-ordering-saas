"use client";

import { useEffect } from "react";
import { useRouter } from "next/navigation";
import { LoaderCircle } from "lucide-react";

import { useSession } from "@/components/auth/session-provider";

/**
 * Client-side gate for the Platform Admin dashboard.
 *
 * This is a UX guard only: the Go API enforces `RequirePlatformAdmin` on every
 * `/platform` request, which is the real security boundary (SECURITY.md §3).
 * A signed-in merchant is sent back to its own dashboard.
 */
export function RequirePlatformAdmin({
  children,
}: {
  children: React.ReactNode;
}) {
  const { status, user } = useSession();
  const router = useRouter();

  useEffect(() => {
    if (status === "anonymous") {
      router.replace("/login");
      return;
    }
    if (status === "authenticated" && !user?.isPlatformAdmin) {
      router.replace("/dashboard");
    }
  }, [status, user, router]);

  if (status === "authenticated" && user?.isPlatformAdmin) {
    return <>{children}</>;
  }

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
