import type { Metadata } from "next";
import { Geist_Mono, Inter, Plus_Jakarta_Sans } from "next/font/google";
import { ToastProvider } from "@/components/ui/toast";
import "./globals.css";

// The product typeface: everything that is not literal code (headings, body,
// buttons, labels, inputs, badges, dashboards) renders in Plus Jakarta Sans,
// exposed as --font-sans and therefore also --font-heading (globals.css).
const jakartaSans = Plus_Jakarta_Sans({
  variable: "--font-sans",
  subsets: ["latin"],
});

// The iOS surfaces (guest ordering and merchant dashboard) swap to Inter — the
// closest web-hosted stand-in for SF Pro — by overriding --font-sans inside
// `.ios-surface`.
const inter = Inter({
  variable: "--font-inter",
  subsets: ["latin"],
});

// Reserved for monospaced/technical output only.
const geistMono = Geist_Mono({
  variable: "--font-mono",
  subsets: ["latin"],
});

export const metadata: Metadata = {
  title: "Restaurant Ordering SaaS",
  description: "Multi-tenant QR ordering platform for restaurants.",
};

export default function RootLayout({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  return (
    <html
      lang="en"
      className={`${jakartaSans.variable} ${inter.variable} ${geistMono.variable} h-full antialiased`}
    >
      <body className="flex min-h-full flex-col">
        <ToastProvider>{children}</ToastProvider>
      </body>
    </html>
  );
}
