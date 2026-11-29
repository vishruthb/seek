"use client";

import { KeyboardEvent, useId, useRef, useState } from "react";

import CodeBlock from "@/components/ui/CodeBlock";
import type { InstallTab } from "@/content/site";

type InstallTabsProps = {
  tabs: InstallTab[];
  label: string;
};

export default function InstallTabs({ tabs, label }: InstallTabsProps) {
  const [activeIndex, setActiveIndex] = useState(0);
  const tabRefs = useRef<(HTMLButtonElement | null)[]>([]);
  const baseId = useId();
  const active = tabs[activeIndex] ?? tabs[0];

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
              className={`focus-ring inline-flex min-h-11 items-center rounded-control border px-2.5 text-body-sm-strong transition-colors duration-150 md:min-h-7 ${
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
      <div
        role="tabpanel"
        id={`${baseId}-panel`}
        aria-labelledby={`${baseId}-tab-${active.id}`}
      >
        <CodeBlock code={active.code} />
      </div>
    </div>
  );
}
