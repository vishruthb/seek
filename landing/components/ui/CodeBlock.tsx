"use client";

import { useEffect, useState } from "react";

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

  return (
    <div className="flex items-start gap-4 rounded-card border border-hairline bg-canvas-soft p-4">
      <pre className="min-w-0 flex-1 whitespace-pre-wrap font-mono text-code-md text-ink [overflow-wrap:anywhere]">
        <code>{code}</code>
      </pre>
      <button
        type="button"
        onClick={handleCopy}
        aria-label={copyButton.ariaLabel}
        className="-my-3 inline-flex min-h-11 shrink-0 items-center rounded-control bg-canvas px-4 text-button text-ink transition-colors duration-150 hover:bg-hairline focus-visible:outline focus-visible:outline-1 focus-visible:outline-offset-2 focus-visible:outline-ink md:-my-2 md:min-h-9"
      >
        {copied ? copyButton.done : copyButton.idle}
      </button>
      <span className="sr-only" aria-live="polite">
        {copied ? copyButton.done : ""}
      </span>
    </div>
  );
}
