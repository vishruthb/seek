"use client";

import { type ReactNode, useEffect, useState } from "react";

// The page header. It stays at the top of every page, opaque, so content
// scrolls cleanly under it. Its hairline only shows once the page has
// scrolled: at the very top there is nothing under the header to divide
// it from.
export default function StickyHeader({ children }: { children: ReactNode }) {
  const [scrolled, setScrolled] = useState(false);

  useEffect(() => {
    const update = () => setScrolled(window.scrollY > 0);
    update();
    window.addEventListener("scroll", update, { passive: true });
    return () => window.removeEventListener("scroll", update);
  }, []);

  return (
    <header
      className={`sticky top-0 z-40 border-b bg-canvas px-4 py-3 transition-colors duration-150 sm:px-6 ${
        scrolled ? "border-hairline" : "border-transparent"
      }`}
    >
      {children}
    </header>
  );
}
