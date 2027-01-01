import MerchantAccountsScreen from "./merchant-accounts-screen";

// Behind the client-side platform session gate in `platform/layout`, so this
// route is not part of the prerender tree (see the overview page).
export const instant = false;

export default function Page() {
  return <MerchantAccountsScreen />;
}
