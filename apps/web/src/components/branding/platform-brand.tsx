"use client";

import { useEffect, useState } from "react";
import { UtensilsCrossed } from "lucide-react";

import { fetchBranding } from "@/lib/api/public";
import type { PlatformBranding } from "@/lib/api/types";

/**
 * Platform branding (Phase 7): the app name and logo the Platform Admin sets,
 * shown in the guest header and the Platform Admin shell. It is a public read,
 * so the guest flow can render it before any login.
 */

/** Shown before the branding loads, or when it cannot be read. */
const DEFAULT_BRANDING: PlatformBranding = { appName: "Restaurant Ordering" };

// The branding is identical for every mount on a page, so it is fetched once
// per page load and shared; a failed fetch clears the cache to allow a retry.
let brandingPromise: Promise<PlatformBranding> | null = null;

function loadBranding(): Promise<PlatformBranding> {
  brandingPromise ??= fetchBranding().catch(() => {
    brandingPromise = null;
    return DEFAULT_BRANDING;
  });
  return brandingPromise;
}

/** The platform app name and logo, with a safe default while it loads. */
export function usePlatformBranding(): PlatformBranding {
  const [branding, setBranding] = useState<PlatformBranding>(DEFAULT_BRANDING);

  useEffect(() => {
    let cancelled = false;
    void loadBranding().then((loaded) => {
      if (!cancelled) setBranding(loaded);
    });
    return () => {
      cancelled = true;
    };
  }, []);

  return branding;
}

/** The guest header brand bar: the platform logo (or a restaurant mark) + name. */
export function GuestBrand() {
  const branding = usePlatformBranding();

  return (
    <span className="flex min-w-0 items-center gap-gutter-xs text-muted-foreground">
      {branding.logoUrl ? (
        /* The storage host is unknown at build time, so a plain <img> is used
           instead of next/image. */
        /* eslint-disable-next-line @next/next/no-img-element */
        <img
          src={branding.logoUrl}
          alt=""
          className="size-4 shrink-0 rounded-sm object-cover"
        />
      ) : (
        <UtensilsCrossed className="size-4 shrink-0 text-primary" aria-hidden />
      )}
      <span className="truncate text-label-md">{branding.appName}</span>
    </span>
  );
}
