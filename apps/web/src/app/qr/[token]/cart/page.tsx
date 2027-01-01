"use client";

import { Suspense, useEffect, useState } from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import { RefreshCw, TriangleAlert, Users } from "lucide-react";

import { GuestCartScreen } from "@/components/menu/guest-cart-screen";
import { GuestShell } from "@/components/menu/guest-shell";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { buttonVariants } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { ApiError } from "@/lib/api/client";
import { resolveQRLocation } from "@/lib/api/public";
import { readParticipantToken } from "@/lib/guest-session";
import type { LocationContext } from "@/lib/api/types";
import { formatTableLocation } from "@/lib/format";
import { cn } from "@/lib/utils";

/**
 * The guest cart route (`/qr/:token/cart`). It resolves the QR token to the
 * location and looks up this device's participant token — the cart is scoped to
 * that participant and location, so the token (not local state) is the
 * identity. A device that has not joined the location's session yet is invited
 * back to the menu rather than shown an empty cart it cannot own.
 */

type State =
  | { status: "loading" }
  | { status: "invalid" }
  | { status: "error"; message: string }
  | { status: "no-session"; context: LocationContext }
  | { status: "ready"; context: LocationContext; participantToken: string };

export default function GuestCartPage() {
  return (
    <Suspense
      fallback={
        <GuestShell>
          <CartSkeleton />
        </GuestShell>
      }
    >
      <GuestCartPageContent />
    </Suspense>
  );
}

function GuestCartPageContent() {
  const params = useParams<{ token: string }>();
  const token = typeof params?.token === "string" ? params.token : "";

  const [resolved, setResolved] = useState<{
    key: string;
    state: State;
  } | null>(null);
  const [reloadToken, setReloadToken] = useState(0);

  const scopeKey = `${token}|${reloadToken}`;
  const state: State = !token
    ? { status: "invalid" }
    : resolved?.key === scopeKey
      ? resolved.state
      : { status: "loading" };

  const menuHref = `/qr/${encodeURIComponent(token)}`;

  useEffect(() => {
    if (!token) return;

    let cancelled = false;
    const key = scopeKey;

    void (async () => {
      let context: LocationContext;
      try {
        context = await resolveQRLocation(token);
      } catch (cause) {
        if (cancelled) return;
        if (cause instanceof ApiError && cause.code === "NOT_FOUND") {
          setResolved({ key, state: { status: "invalid" } });
          return;
        }
        setResolved({
          key,
          state: {
            status: "error",
            message:
              cause instanceof ApiError
                ? cause.message
                : "Tidak dapat menghubungi server.",
          },
        });
        return;
      }

      if (cancelled) return;
      const participantToken = readParticipantToken(context.table.id);
      setResolved({
        key,
        state: participantToken
          ? { status: "ready", context, participantToken }
          : { status: "no-session", context },
      });
    })();

    return () => {
      cancelled = true;
    };
  }, [token, scopeKey]);

  // The ready cart owns its own shell (it renders the checkout bar and the
  // count in the nav from its own state); the resolve states keep a plain shell.
  if (state.status === "ready") {
    return (
      <GuestCartScreen
        locationToken={token}
        participantToken={state.participantToken}
        locationLabel={formatTableLocation(
          state.context.table,
          state.context.location,
        )}
        menuHref={menuHref}
        restaurantLogos={Object.fromEntries(
          state.context.restaurants.map((restaurant) => [
            restaurant.outletId,
            restaurant.logoUrl,
          ]),
        )}
      />
    );
  }

  return (
    <GuestShell>
      {state.status === "loading" ? <CartSkeleton /> : null}

      {state.status === "invalid" ? (
        <Card>
          <CardHeader>
            <span className="flex size-9 items-center justify-center rounded-full bg-destructive/10 text-destructive">
              <TriangleAlert className="size-4.5" aria-hidden />
            </span>
            <CardTitle>Kode QR tidak berlaku</CardTitle>
            <CardDescription>
              Kode ini tidak dikenali atau lokasinya sedang tidak aktif. Minta
              staf untuk mencetak ulang kode QR.
            </CardDescription>
          </CardHeader>
        </Card>
      ) : null}

      {state.status === "error" ? (
        <Alert variant="destructive">
          <AlertTitle>Gagal membuka keranjang</AlertTitle>
          <AlertDescription className="flex flex-col items-start gap-3">
            <span>{state.message}</span>
            <button
              type="button"
              onClick={() => setReloadToken((value) => value + 1)}
              className={cn(buttonVariants({ variant: "outline", size: "sm" }))}
            >
              <RefreshCw aria-hidden />
              Coba lagi
            </button>
          </AlertDescription>
        </Alert>
      ) : null}

      {state.status === "no-session" ? (
        <Card>
          <CardHeader>
            <span className="flex size-9 items-center justify-center rounded-full bg-primary/10 text-primary">
              <Users className="size-4.5" aria-hidden />
            </span>
            <CardTitle>Sesi belum dimulai</CardTitle>
            <CardDescription>
              Mulai sesi dari menu{" "}
              {formatTableLocation(state.context.table, state.context.location)}{" "}
              untuk membuka keranjang di perangkat ini.
            </CardDescription>
          </CardHeader>
          <CardContent>
            <Link
              href={menuHref}
              className={cn(
                buttonVariants({ variant: "default", size: "lg" }),
                "w-full",
              )}
            >
              Buka menu
            </Link>
          </CardContent>
        </Card>
      ) : null}
    </GuestShell>
  );
}

function CartSkeleton() {
  return (
    <div className="flex flex-col gap-section">
      <Skeleton className="h-16 w-2/3 rounded-md" />
      <Skeleton className="h-40 w-full rounded-md" />
      <Skeleton className="h-24 w-full rounded-md" />
    </div>
  );
}
