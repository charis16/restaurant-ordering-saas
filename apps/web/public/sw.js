/*
 * Service worker for Web Push order notifications (ADR-045).
 *
 * The API encrypts a JSON payload ({ title, body, url, tag }) and the push
 * service delivers it here even when no tab is open. We render it as an OS
 * notification and tell any open page (via postMessage) to refetch, so a
 * merchant or customer sees a new status without reloading by hand. Clicking
 * the notification focuses the app — a matching open tab when there is one,
 * otherwise the payload's URL.
 */

/** Handshake with the page; must match PUSH_MESSAGE_TYPE in src/lib/push.ts. */
const PUSH_MESSAGE_TYPE = "order-push";

self.addEventListener("install", () => {
  self.skipWaiting();
});

self.addEventListener("activate", (event) => {
  event.waitUntil(self.clients.claim());
});

self.addEventListener("push", (event) => {
  const payload = readPayload(event);
  const title = payload.title || "Pesanan";

  event.waitUntil(
    (async () => {
      await self.registration.showNotification(title, {
        body: payload.body || "",
        // One tag per subject collapses a backlog into the latest status.
        tag: payload.tag || undefined,
        data: { url: payload.url || "" },
      });

      const clients = await self.clients.matchAll({
        type: "window",
        includeUncontrolled: true,
      });
      for (const client of clients) {
        client.postMessage({ type: PUSH_MESSAGE_TYPE });
      }
    })(),
  );
});

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  const target = (event.notification.data && event.notification.data.url) || "";
  event.waitUntil(focusOrOpen(target));
});

/** The payload is JSON; a malformed or empty push degrades to a plain notice. */
function readPayload(event) {
  if (!event.data) return {};
  try {
    return event.data.json() || {};
  } catch {
    return {};
  }
}

/**
 * Focus the right tab, or open one. A merchant notification carries a dashboard
 * URL, so the matching tab is focused or the URL is opened. A customer
 * notification carries no URL, so the open tracking tab is the target.
 */
async function focusOrOpen(url) {
  const clients = await self.clients.matchAll({
    type: "window",
    includeUncontrolled: true,
  });
  const origin = self.location.origin;
  const wanted = url ? new URL(url, origin) : null;

  if (!wanted) {
    if (clients.length > 0) {
      await clients[0].focus();
      return;
    }
    await self.clients.openWindow(origin + "/");
    return;
  }

  for (const client of clients) {
    if (new URL(client.url).pathname === wanted.pathname) {
      await client.focus();
      return;
    }
  }

  await self.clients.openWindow(wanted.href);
}
