"use client";

import { KeyboardEvent, useEffect, useId, useRef, useState } from "react";

import CodeBlock from "@/components/ui/CodeBlock";
import type { InstallTab } from "@/content/site";

type InstallTabsProps = {
  tabs: InstallTab[];
  label: string;
};

export default function InstallTabs({ tabs, label }: InstallTabsProps) {
  const [activeIndex, setActiveIndex] = useState(0);
  const tabRefs = useRef<(HTMLButtonElement | null)[]>([]);
  const sizerRefs = useRef<(HTMLDivElement | null)[]>([]);
  // Height of each tab's code box, measured from the hidden copies below.
  const [heights, setHeights] = useState<number[]>([]);
  const baseId = useId();
  const active = tabs[activeIndex] ?? tabs[0];

  useEffect(() => {
    const measure = () => setHeights(sizerRefs.current.map((node) => node?.offsetHeight ?? 0));
    measure();
    if (typeof ResizeObserver === "undefined") {
      return undefined;
    }
    const observer = new ResizeObserver(measure);
    sizerRefs.current.forEach((node) => node && observer.observe(node));
    return () => observer.disconnect();
  }, [tabs.length]);

  function handleKeyDown(event: KeyboardEvent<HTMLButtonElement>) {
    let next = activeIndex;
    if (event.key === "ArrowRight") next = (activeIndex + 1) % tabs.length;
    else if (event.key === "ArrowLeft") next = (activeIndex - 1 + tabs.length) % tabs.length;
    else if (event.key === "Home") next = 0;
    else if (event.key === "End") next = tabs.length - 1;
    else return;
    event.preventDefault();
    setActiveIndex(next);
    tabRefs.current[next]?.focus();
  }

  return (
    <div>
      <div role="tablist" aria-label={label} className="mb-2 flex flex-wrap gap-2">
        {tabs.map((tab, index) => {
          const selected = index === activeIndex;
          return (
            <button
              key={tab.id}
              ref={(node) => {
                tabRefs.current[index] = node;
              }}
              type="button"
              role="tab"
              id={`${baseId}-tab-${tab.id}`}
              aria-selected={selected}
              aria-controls={`${baseId}-panel`}
              tabIndex={selected ? 0 : -1}
              onClick={() => setActiveIndex(index)}
              onKeyDown={handleKeyDown}
              className={`focus-ring inline-flex min-h-11 items-center rounded-control border px-2.5 font-mono text-body-sm-strong transition-colors duration-150 md:min-h-7 ${
                selected
                  ? "border-hairline bg-canvas-soft text-ink"
                  : "border-transparent text-body hover:text-ink"
              }`}
            >
              {tab.label}
            </button>
          );
        })}
      </div>
      {/* Every tab's code box is laid out, hidden, in the same cell, so the
          cell is always as tall as the tallest one and nothing around it
          moves when the tab changes. The visible box eases to its new height
          inside that space. */}
      <div className="grid">
        {tabs.map((tab, index) => (
          <div
            key={tab.id}
            ref={(node) => {
              sizerRefs.current[index] = node;
            }}
            aria-hidden="true"
            className="invisible col-start-1 row-start-1 self-start"
          >
            <CodeBlock code={tab.code} copy={tab.copy} />
          </div>
        ))}
        <div
          role="tabpanel"
          id={`${baseId}-panel`}
          aria-labelledby={`${baseId}-tab-${active.id}`}
          className="col-start-1 row-start-1 self-start"
        >
          <CodeBlock code={active.code} copy={active.copy} height={heights[activeIndex] || undefined} />
        </div>
      </div>
    </div>
  );
}
