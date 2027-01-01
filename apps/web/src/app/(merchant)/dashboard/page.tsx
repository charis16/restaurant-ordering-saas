import DashboardOverviewScreen from "./dashboard-screen";

// The dashboard sits behind the client-side session gate in `(merchant)/layout`,
// so this route is never part of the prerender tree and next.js cannot validate
// instant navigation for it. The screen below is a client component by design.
export const instant = false;

export default function Page() {
  return <DashboardOverviewScreen />;
}
