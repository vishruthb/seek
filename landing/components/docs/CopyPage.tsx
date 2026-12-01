"use client";

import { useEffect, useState } from "react";

type CopyPageProps = {
  // The whole page as Markdown, built on the server.
  markdown: string;
  idle: string;
  done: string;
};

export default function CopyPage({ markdown, idle, done }: CopyPageProps) {
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    if (!copied) {
      return undefined;
    }
    const timer = window.setTimeout(() => setCopied(false), 1400);
    return () => window.clearTimeout(timer);
  }, [copied]);

  async function handleCopy() {
    try {
      await navigator.clipboard.writeText(markdown);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  }

  return (
    <>
      <button
        type="button"
        onClick={handleCopy}
        className="focus-ring inline-flex min-h-11 shrink-0 items-center rounded-control border border-hairline px-3 font-mono text-button text-body transition-colors duration-150 hover:bg-canvas-soft hover:text-ink md:min-h-8"
      >
        {copied ? done : idle}
      </button>
      <span className="sr-only" aria-live="polite">
        {copied ? done : ""}
      </span>
    </>
  );
}
