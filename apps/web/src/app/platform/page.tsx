import PlatformOverviewScreen from "./platform-overview-screen";

// The platform dashboard sits behind the client-side session gate in
// `platform/layout`, so this route is never part of the prerender tree and
// next.js cannot validate instant navigation for it. The screen is a client
// component by design.
export const instant = false;

export default function Page() {
  return <PlatformOverviewScreen />;
}
