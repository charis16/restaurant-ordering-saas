"use client";

import { useCallback, useEffect, useRef, useState } from "react";

import { ApiError } from "@/lib/api/client";
import { fetchPushConfig } from "@/lib/api/public";
import type { PushConfig, PushSubscriptionInput } from "@/lib/api/types";

/**
 * Web Push client plumbing (ADR-045).
 *
 * The browser owns the subscription: we register the service worker in
 * `public/sw.js`, ask for notification permission, and subscribe with the
 * server's VAPID public key. The resulting endpoint is stored server-side by
 * the caller — a merchant's tenant or the guest's order — so the API can fan a
 * status change out to this device. `usePushNotifications` bundles the browser
 * work with the "refetch on push" bridge the order screens need.
 */

const SERVICE_WORKER_PATH = "/sw.js";
/** Must match PUSH_MESSAGE_TYPE in public/sw.js. */
const PUSH_MESSAGE_TYPE = "order-push";

export type PushState =
  /** Still deciding: checking support, config, and the device's current choice. */
  | "loading"
  /** This browser has no service worker / push / notification support. */
  | "unsupported"
  /** The server has no VAPID keys, so it cannot deliver anything. */
  | "unavailable"
  /** The user blocked notifications for this site in the browser. */
  | "denied"
  /** Permission has not been asked yet: offer the one-time allow prompt. */
  | "prompt"
  /** Subscribed — this device receives notifications. */
  | "on"
  /** The permission request is in flight. */
  | "busy";

export type PushNotifications = {
  state: PushState;
  /**
   * Asks for notification permission and, once granted, stores the
   * subscription. Must be called from a user gesture (a click), which is why it
   * exists only for the pre-permission prompt.
   */
  requestPermission: () => Promise<void>;
  /** The last failure, surfaced once by the caller. */
  error: string | null;
};

/** Whether this browser can do Web Push at all (feature-detect, never assume). */
export function pushSupported(): boolean {
  return (
    typeof window !== "undefined" &&
    "serviceWorker" in navigator &&
    "PushManager" in window &&
    "Notification" in window
  );
}

/** Registers the shared service worker once; null when registration fails. */
async function ensureRegistration(): Promise<ServiceWorkerRegistration | null> {
  try {
    return await navigator.serviceWorker.register(SERVICE_WORKER_PATH);
  } catch {
    return null;
  }
}

/** The device's current subscription, or null when it has none. */
export async function readBrowserSubscription(): Promise<PushSubscriptionInput | null> {
  if (!pushSupported()) return null;
  try {
    const registration = await navigator.serviceWorker.getRegistration();
    const subscription = await registration?.pushManager.getSubscription();
    return subscription ? toInput(subscription) : null;
  } catch {
    return null;
  }
}

/** Subscribes this browser with the server's VAPID public key. */
async function subscribeBrowser(
  applicationServerKey: string,
): Promise<PushSubscriptionInput | null> {
  try {
    const registration =
      (await navigator.serviceWorker.getRegistration()) ??
      (await ensureRegistration());
    if (!registration) return null;

    const subscription =
      (await registration.pushManager.getSubscription()) ??
      (await registration.pushManager.subscribe({
        userVisibleOnly: true,
        applicationServerKey: urlBase64ToUint8Array(applicationServerKey),
      }));

    return toInput(subscription);
  } catch {
    return null;
  }
}

function toInput(subscription: PushSubscription): PushSubscriptionInput | null {
  const json = subscription.toJSON();
  const endpoint = json.endpoint ?? subscription.endpoint;
  const p256dh = json.keys?.p256dh;
  const auth = json.keys?.auth;
  if (!endpoint || !p256dh || !auth) return null;
  return { endpoint, keys: { p256dh, auth } };
}

/**
 * The VAPID key arrives base64url; PushManager wants raw bytes. The explicit
 * `ArrayBuffer` type parameter keeps the result assignable to
 * `applicationServerKey`, which rejects a possibly-shared buffer.
 */
function urlBase64ToUint8Array(base64: string): Uint8Array<ArrayBuffer> {
  const padding = "=".repeat((4 - (base64.length % 4)) % 4);
  const normalized = (base64 + padding).replace(/-/g, "+").replace(/_/g, "/");
  const raw = window.atob(normalized);
  const bytes = new Uint8Array(raw.length);
  for (let index = 0; index < raw.length; index += 1) {
    bytes[index] = raw.charCodeAt(index);
  }
  return bytes;
}

type UsePushOptions = {
  /** Persists one subscription for the current subject (tenant or order). */
  subscribe: (subscription: PushSubscriptionInput) => Promise<void>;
  /** Runs when a push arrives or the tab becomes visible again. */
  onRefresh: () => void;
  /**
   * The subject the subscription is scoped to — a tenant id for a merchant, an
   * order token for a guest. Changing it re-persists the device subscription
   * under the new subject so the right orders reach this device.
   */
  syncKey: string;
};

/**
 * Owns one device's push subscription for the current order screen. There is no
 * on/off control: once the browser grants permission the subscription is
 * established automatically, and while permission is still unasked the caller
 * shows a one-time allow prompt (`state === "prompt"`). `state === "on"` means
 * the device is subscribed. Everything is best-effort — a browser without push
 * reports `unsupported` and the caller renders nothing.
 */
export function usePushNotifications({
  subscribe,
  onRefresh,
  syncKey,
}: UsePushOptions): PushNotifications {
  const [state, setState] = useState<PushState>("loading");
  const [error, setError] = useState<string | null>(null);

  // Callbacks live in refs so identity changes never re-run an effect.
  const subscribeRef = useRef(subscribe);
  const refreshRef = useRef(onRefresh);
  const stateRef = useRef<PushState>("loading");
  const configRef = useRef<PushConfig | null>(null);

  useEffect(() => {
    subscribeRef.current = subscribe;
  }, [subscribe]);
  useEffect(() => {
    refreshRef.current = onRefresh;
  }, [onRefresh]);
  useEffect(() => {
    stateRef.current = state;
  }, [state]);

  // Resolve support, server availability, and the device's current choice once.
  useEffect(() => {
    let cancelled = false;

    void (async () => {
      if (!pushSupported()) {
        setState("unsupported");
        return;
      }

      let config: PushConfig | null = null;
      try {
        config = await fetchPushConfig();
      } catch {
        config = null;
      }
      if (cancelled) return;
      configRef.current = config;

      if (!config?.enabled || !config.publicKey) {
        setState("unavailable");
        return;
      }
      if (Notification.permission === "denied") {
        setState("denied");
        return;
      }
      if (Notification.permission !== "granted") {
        // Not asked yet — the caller offers the one-time allow prompt.
        setState("prompt");
        return;
      }

      // Already granted: subscribe silently, no user action required.
      const subscription = await subscribeBrowser(config.publicKey);
      if (cancelled) return;
      if (!subscription) {
        setState("unavailable");
        return;
      }
      // Best-effort: the syncKey effect re-persists once the subject is known.
      await subscribeRef.current(subscription).catch(() => {});
      if (cancelled) return;
      setState("on");
    })();

    return () => {
      cancelled = true;
    };
  }, []);

  // A push from the service worker, or a returning tab, refetches the order.
  useEffect(() => {
    if (!pushSupported()) return;

    const onMessage = (event: MessageEvent) => {
      if (
        (event.data as { type?: string } | null)?.type === PUSH_MESSAGE_TYPE
      ) {
        refreshRef.current();
      }
    };
    const onVisibility = () => {
      if (document.visibilityState === "visible") refreshRef.current();
    };

    navigator.serviceWorker.addEventListener("message", onMessage);
    document.addEventListener("visibilitychange", onVisibility);
    return () => {
      navigator.serviceWorker.removeEventListener("message", onMessage);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, []);

  // Re-scope the device subscription when the subject changes (e.g. a merchant
  // switches tenant) so the new subject's orders reach this device.
  useEffect(() => {
    if (stateRef.current !== "on") return;
    void (async () => {
      const subscription = await readBrowserSubscription();
      if (subscription)
        await subscribeRef.current(subscription).catch(() => {});
    })();
  }, [syncKey]);

  const requestPermission = useCallback(async () => {
    setError(null);
    setState("busy");
    try {
      // Ask first, straight from the click, so the browser keeps the gesture.
      const permission = await Notification.requestPermission();
      if (permission !== "granted") {
        setState(permission === "denied" ? "denied" : "prompt");
        return;
      }

      const config = configRef.current ?? (await fetchPushConfig());
      if (!config.enabled || !config.publicKey) {
        setState("unavailable");
        return;
      }

      const subscription = await subscribeBrowser(config.publicKey);
      if (!subscription) {
        setState("unavailable");
        setError("Notifikasi tidak dapat diaktifkan di peramban ini.");
        return;
      }

      await subscribeRef.current(subscription);
      setState("on");
    } catch (cause) {
      setState("prompt");
      setError(
        cause instanceof ApiError
          ? cause.message
          : "Notifikasi tidak dapat diaktifkan.",
      );
    }
  }, []);

  return { state, requestPermission, error };
}
