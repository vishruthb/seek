"use client";

import { Fragment, useEffect, useState } from "react";

import { copyButton } from "@/content/site";

type CodeBlockProps = {
  code: string;
};

export default function CodeBlock({ code }: CodeBlockProps) {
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
      await navigator.clipboard.writeText(code);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  }

  // Allow line breaks after a path "/" (not inside "://"), so a long URL
  // wraps at a path boundary.
  const parts = code.split(/(?<=[^/:]\/)(?=[^/])/);

  return (
    <div className="flex items-start gap-2 rounded-card border border-hairline bg-canvas-soft py-3 pr-2 pl-4">
      <pre className="min-w-0 flex-1 whitespace-pre-wrap py-0.5 font-mono text-code-md text-ink [overflow-wrap:anywhere]">
        <code>
          {parts.map((part, index) => (
            <Fragment key={index}>
              {index > 0 ? <wbr /> : null}
              {part}
            </Fragment>
          ))}
        </code>
      </pre>
      <button
        type="button"
        onClick={handleCopy}
        aria-label={copyButton.ariaLabel}
        className="focus-ring -my-2 inline-flex min-h-11 shrink-0 items-center rounded-control px-3 text-button text-body transition-colors duration-150 hover:bg-hairline hover:text-ink md:-my-1 md:min-h-8"
      >
        {copied ? copyButton.done : copyButton.idle}
      </button>
      <span className="sr-only" aria-live="polite">
        {copied ? copyButton.done : ""}
      </span>
    </div>
  );
}
