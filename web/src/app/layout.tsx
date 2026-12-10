import type { Metadata, Viewport } from "next";
import { cookies } from "next/headers";
import { ToastProvider } from "@/components/ui";
import { SessionGate } from "@/components/shell/SessionGate";
import { ServiceWorker } from "@/components/shell/ServiceWorker";
import { I18nProvider } from "@/lib/i18n";
import { LANG_COOKIE, THEME_SCRIPT, isLocale } from "@/lib/settings";
import "./globals.css";

export const metadata: Metadata = {
  title: { default: "Xosting Panel", template: "%s · Xosting Panel" },
  description: "Manage your xosting.net hosting from your phone: files, sites, SSL, databases, FTP, cron and mail.",
  applicationName: "Xosting Panel",
  manifest: "/manifest.webmanifest",
  appleWebApp: { capable: true, title: "Xosting", statusBarStyle: "default" },
  icons: {
    icon: [
      { url: "/icons/favicon-32x32.png", sizes: "32x32", type: "image/png" },
      { url: "/icons/favicon-16x16.png", sizes: "16x16", type: "image/png" },
    ],
    apple: "/icons/apple-touch-icon.png",
  },
  robots: { index: false, follow: false },
  formatDetection: { telephone: false, email: false, address: false },
};

export const viewport: Viewport = {
  width: "device-width",
  initialScale: 1,
  viewportFit: "cover",
  themeColor: "#f4f5f7",
};

export default async function RootLayout({ children }: { children: React.ReactNode }) {
  const jar = await cookies();
  const lang = jar.get(LANG_COOKIE)?.value;
  const locale = isLocale(lang) ? lang : "uz";
  const theme = jar.get("xosting-theme")?.value === "dark" ? "dark" : "light";
  return (
    <html lang={locale} data-theme={theme} suppressHydrationWarning>
      <head>
        <script dangerouslySetInnerHTML={{ __html: THEME_SCRIPT }} />
      </head>
      <body>
        <I18nProvider initial={locale}>
          <ToastProvider>
            <SessionGate>{children}</SessionGate>
          </ToastProvider>
        </I18nProvider>
        <ServiceWorker />
      </body>
    </html>
  );
}
