"use client";

import { useEffect, useState } from "react";

type TocProps = {
  label: string;
  sections: { id: string; title: string }[];
};

// How far below the top of the window a heading counts as reached: the
// sticky nav plus some room.
const OFFSET = 120;

// The docs contents list. It marks the section being read: the last one
// whose heading has passed the top of the window, or the final one once
// the page is scrolled to its end. The mark is an arrow in shu, and the
// title takes the brighter text color.
export default function Toc({ label, sections }: TocProps) {
  const [active, setActive] = useState(sections[0]?.id);

  useEffect(() => {
    // Reads sixteen headings at most, so it runs on every scroll event
    // without waiting for a frame.
    const update = () => {
      const atEnd =
        window.innerHeight + window.scrollY >= document.documentElement.scrollHeight - 2;
      let current = sections[0]?.id;
      if (atEnd) {
        current = sections[sections.length - 1]?.id;
      } else {
        for (const section of sections) {
          const heading = document.getElementById(section.id);
          if (heading && heading.getBoundingClientRect().top <= OFFSET) {
            current = section.id;
          }
        }
      }
      setActive(current);
    };
    update();
    window.addEventListener("scroll", update, { passive: true });
    window.addEventListener("resize", update);
    return () => {
      window.removeEventListener("scroll", update);
      window.removeEventListener("resize", update);
    };
  }, [sections]);

  return (
    <nav
      aria-label={label}
      className="lg:sticky lg:top-24 lg:col-start-1 lg:row-span-2 lg:row-start-1 lg:self-start"
    >
      <ul className="m-0 flex list-none flex-wrap gap-x-5 gap-y-1 p-0 font-mono text-body-sm lg:flex-col lg:gap-y-0">
        {sections.map((section) => {
          const current = section.id === active;
          return (
            <li key={section.id}>
              <a
                href={`#${section.id}`}
                aria-current={current ? "location" : undefined}
                className={`focus-ring relative inline-flex min-h-11 items-center rounded-control transition-colors duration-150 hover:text-ink lg:min-h-8 ${
                  current ? "text-ink" : "text-body"
                }`}
              >
                {/* Sits in the margin on wide screens, so the titles stay aligned. */}
                <svg
                  aria-hidden="true"
                  viewBox="0 0 12 10"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.5"
                  strokeLinecap="square"
                  className={`absolute -left-5 hidden h-[0.62em] w-[0.744em] text-shu transition-opacity duration-150 lg:block ${
                    current ? "opacity-100" : "opacity-0"
                  }`}
                >
                  <path d="M1 5h9M6 1l4 4-4 4" />
                </svg>
                {section.title}
              </a>
            </li>
          );
        })}
      </ul>
    </nav>
  );
}
