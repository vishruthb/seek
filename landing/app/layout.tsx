import type { Metadata } from "next";
import { Analytics } from "@vercel/analytics/next";
import { DM_Mono, Inter } from "next/font/google";

import { meta } from "@/content/site";

import "./globals.css";

const inter = Inter({
  subsets: ["latin"],
  variable: "--font-inter",
});

// 500 is the bold used for headings and the brand inside terminal windows.
const dmMono = DM_Mono({
  subsets: ["latin"],
  weight: ["400", "500"],
  variable: "--font-dm-mono",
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

export default function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode;
}>) {
  return (
    <html lang="en" className={`${inter.variable} ${dmMono.variable}`}>
      <body className="bg-canvas font-sans text-body-md text-ink antialiased">
        {children}
        <Analytics />
      </body>
    </html>
  );
}
