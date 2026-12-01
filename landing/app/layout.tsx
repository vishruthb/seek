import type { Metadata } from "next";
import { Analytics } from "@vercel/analytics/next";
import localFont from "next/font/local";

import { meta } from "@/content/site";

import "./globals.css";

// ABC Diatype by Dinamo: Regular for text, Medium for headings and
// controls, Bold for small titles. Diatype Mono for code and terminals.
const diatype = localFont({
  src: [
    { path: "./fonts/ABCDiatype-Regular.woff2", weight: "400", style: "normal" },
    { path: "./fonts/ABCDiatype-Medium.woff2", weight: "500", style: "normal" },
    { path: "./fonts/ABCDiatype-Bold.woff2", weight: "700", style: "normal" },
  ],
  variable: "--font-diatype",
  display: "swap",
});

const diatypeMono = localFont({
  src: [
    { path: "./fonts/ABCDiatypeMono-Regular.woff2", weight: "400", style: "normal" },
    { path: "./fonts/ABCDiatypeMono-Medium.woff2", weight: "500", style: "normal" },
  ],
  variable: "--font-diatype-mono",
  display: "swap",
});

const basePath = process.env.NEXT_PUBLIC_BASE_PATH ?? "";

export const metadata: Metadata = {
  title: meta.title,
  description: meta.description,
  metadataBase: new URL(meta.url),
  icons: {
    icon: [
      {
        url: `${basePath}/favicon-dark.svg`,
        type: "image/svg+xml",
        media: "(prefers-color-scheme: dark)",
      },
      {
        url: `${basePath}/favicon-light.svg`,
        type: "image/svg+xml",
        media: "(prefers-color-scheme: light)",
      },
    ],
  },
  openGraph: {
    title: meta.title,
    description: meta.ogDescription,
    type: "website",
    url: meta.url,
  },
};

// Applies a saved color scheme before the first paint, so the page does not
// flash the other one. The key matches components/ui/ThemeSwitch.tsx.
const themeScript = `(function(){try{var t=localStorage.getItem("theme");if(t==="light"||t==="dark"){document.documentElement.dataset.theme=t}}catch(e){}})()`;

export default function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode;
}>) {
  return (
    // The script below may set data-theme before React loads, so the
    // attribute can differ from the server's markup.
    <html
      lang="en"
      className={`${diatype.variable} ${diatypeMono.variable}`}
      suppressHydrationWarning
    >
      <head>
        <script dangerouslySetInnerHTML={{ __html: themeScript }} />
      </head>
      <body className="bg-canvas font-sans text-body-md text-ink antialiased">
        {children}
        <Analytics />
      </body>
    </html>
  );
}
