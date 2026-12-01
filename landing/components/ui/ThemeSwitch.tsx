"use client";

import { type ReactNode, useEffect, useState } from "react";

import { theme } from "@/content/site";

type Choice = "system" | "light" | "dark";

// Must match the script in app/layout.tsx, which applies the saved choice
// before the page paints.
const KEY = "theme";

// Block-cut icons, drawn on a 16px grid with square ends: a screen for the
// device's own scheme, a square sun with four rays, and a moon cut from a
// square by a smaller square.
const icons: Record<Choice, ReactNode> = {
  system: (
    <>
      <path d="M2.5 3.5h11v7h-11z" />
      <path d="M5.5 13.5h5" />
    </>
  ),
  light: (
    <>
      <path d="M5.5 5.5h5v5h-5z" />
      <path d="M8 1.5v1.5M8 13v1.5M1.5 8H3M13 8h1.5" />
    </>
  ),
  dark: <path d="M6.5 2.5h-4v11h11v-4h-7z" fill="currentColor" />,
};

// Picks the color scheme. "System" follows the device; the other two are
// saved in this browser and set on <html> as data-theme, which the light
// and dark values in globals.css key on. Three joined squares, like one
// control cut into cells.
export default function ThemeSwitch() {
  const [choice, setChoice] = useState<Choice>("system");

  useEffect(() => {
    const saved = document.documentElement.dataset.theme;
    if (saved === "light" || saved === "dark") {
      setChoice(saved);
    }
  }, []);

  function choose(next: Choice) {
    setChoice(next);
    try {
      if (next === "system") {
        delete document.documentElement.dataset.theme;
        window.localStorage.removeItem(KEY);
      } else {
        document.documentElement.dataset.theme = next;
        window.localStorage.setItem(KEY, next);
      }
    } catch {
      // Storage can be blocked; the choice then lasts for this page only.
    }
  }

  return (
    <div role="group" aria-label={theme.label} className="flex border border-hairline">
      {theme.options.map((option, index) => {
        const selected = option.id === choice;
        return (
          <button
            key={option.id}
            type="button"
            aria-pressed={selected}
            aria-label={option.label}
            title={option.label}
            onClick={() => choose(option.id)}
            className={`focus-ring inline-flex size-11 items-center justify-center transition-colors duration-150 md:size-8 ${
              index > 0 ? "border-l border-hairline" : ""
            } ${selected ? "bg-canvas-soft text-ink" : "text-body hover:text-ink"}`}
          >
            <svg
              aria-hidden="true"
              viewBox="0 0 16 16"
              className="size-4"
              fill="none"
              stroke="currentColor"
              strokeWidth="1.5"
              strokeLinecap="square"
              strokeLinejoin="miter"
            >
              {icons[option.id]}
            </svg>
          </button>
        );
      })}
    </div>
  );
}
