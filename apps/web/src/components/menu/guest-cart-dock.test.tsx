import { act, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { GuestCartDock } from "@/components/menu/guest-cart-dock";

/** The original `matchMedia` (absent in jsdom), restored after each test. */
const originalMatchMedia = window.matchMedia;

/**
 * The dock owns its own entrance and exit: it appears with the first item,
 * updates in place while the cart keeps changing, and slides away again once
 * the cart empties — staying briefly mounted so the exit can finish, but never
 * clickable while it leaves. These tests drive that lifecycle directly, with
 * `next/link` stubbed so the animation classes stay inspectable.
 */

vi.mock("next/link", () => ({
  default: ({
    href,
    children,
    ...rest
  }: {
    href: string;
    children: React.ReactNode;
  } & React.AnchorHTMLAttributes<HTMLAnchorElement>) => (
    <a href={href} {...rest}>
      {children}
    </a>
  ),
}));

type DockProps = React.ComponentProps<typeof GuestCartDock>;

const cartHref = "/qr/loc-token/cart";

/** One dock render; `rerender` reuses this so the element keeps its identity. */
function dock(props: Partial<DockProps> = {}) {
  return (
    <GuestCartDock
      visible={false}
      itemCount={0}
      totalAmount={0}
      href={cartHref}
      {...props}
    />
  );
}

/**
 * Replace `window.matchMedia` for a test. jsdom does not implement it, so this
 * both installs the API and reports the requested preference.
 */
function preferReducedMotion(reduced: boolean) {
  window.matchMedia = ((query: string) => ({
    matches: reduced && query.includes("prefers-reduced-motion"),
    media: query,
    onchange: null,
    addListener: () => {},
    removeListener: () => {},
    addEventListener: () => {},
    removeEventListener: () => {},
    dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
}

afterEach(() => {
  window.matchMedia = originalMatchMedia;
});

describe("GuestCartDock", () => {
  it("stays out of the layout while the cart is empty", () => {
    const { container } = render(dock());

    expect(container.firstChild).toBeNull();
    expect(screen.queryByRole("link")).toBeNull();
  });

  it("slides in with the first item and stays interactive", () => {
    const { container } = render(
      dock({ visible: true, itemCount: 1, totalAmount: 27_500 }),
    );

    const link = container.querySelector("a");
    expect(link).not.toBeNull();
    expect(link!.className).toContain("animate-in");
    expect(link!.className).not.toContain("animate-out");
    // Clickable, and reachable by assistive tech, once it has arrived.
    expect(link!.className).not.toContain("pointer-events-none");
    expect(link!.getAttribute("aria-hidden")).toBe("false");
    expect(screen.getByText("1 item di keranjang")).toBeTruthy();
    expect(screen.getByText(/27\.500/)).toBeTruthy();
  });

  it("updates the count in place without replaying the entrance", () => {
    const view = render(
      dock({ visible: true, itemCount: 1, totalAmount: 27_500 }),
    );
    const before = view.container.querySelector("a");

    view.rerender(dock({ visible: true, itemCount: 3, totalAmount: 82_500 }));

    const after = view.container.querySelector("a");
    // Same DOM node: no unmount/remount, so the entrance never restarts.
    expect(after).toBe(before);
    expect(after!.className).toContain("animate-in");
    expect(screen.getByText("3 item di keranjang")).toBeTruthy();
    expect(screen.getByText(/82\.500/)).toBeTruthy();
  });

  it("slides out, becomes non-interactive, then leaves the layout", async () => {
    const { container, rerender } = render(
      dock({ visible: true, itemCount: 2, totalAmount: 55_000 }),
    );

    rerender(dock({ visible: false }));

    const leaving = container.querySelector("a");
    expect(leaving).not.toBeNull();
    expect(leaving!.className).toContain("animate-out");
    // Out of reach while it goes: no pointer events, no tab stop, hidden.
    expect(leaving!.className).toContain("pointer-events-none");
    expect(leaving!.getAttribute("aria-hidden")).toBe("true");
    expect(leaving!.getAttribute("tabindex")).toBe("-1");

    await waitFor(() => expect(container.querySelector("a")).toBeNull());
  });

  it("comes back if the cart refills while it is leaving", async () => {
    const { container, rerender } = render(
      dock({ visible: true, itemCount: 1, totalAmount: 27_500 }),
    );

    rerender(dock({ visible: false }));
    expect(container.querySelector("a")!.className).toContain("animate-out");

    rerender(dock({ visible: true, itemCount: 1, totalAmount: 27_500 }));
    const revived = container.querySelector("a");
    expect(revived!.className).toContain("animate-in");
    expect(revived!.getAttribute("aria-hidden")).toBe("false");

    // The abandoned exit timer must not unmount the revived dock.
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 260));
    });
    expect(container.querySelector("a")).not.toBeNull();
  });

  it("skips the exit motion when reduced motion is requested", () => {
    preferReducedMotion(true);
    const { container, rerender } = render(
      dock({ visible: true, itemCount: 1, totalAmount: 27_500 }),
    );
    // The escape hatch is always on the element for the CSS to honour.
    expect(container.querySelector("a")!.className).toContain(
      "motion-reduce:animate-none",
    );

    rerender(dock({ visible: false }));

    // Gone at once, with no exit frame to wait through.
    expect(container.querySelector("a")).toBeNull();
  });
});
