"use client";

import { Fragment, type MouseEvent, useEffect, useState } from "react";

import { copyButton } from "@/content/site";

type CodeBlockProps = {
  code: string;
  // What Copy puts on the clipboard, when it differs from what is shown:
  // steps shown on separate lines but copied as one command.
  copy?: string;
  // Shows a shell prompt before a one-line command. It is not copied.
  prompt?: boolean;
  // Makes Copy the main action of its section.
  primary?: boolean;
  // A height in pixels to hold, so the box can ease between two sizes when
  // its code changes. Without it the box is as tall as its code.
  height?: number;
};

export default function CodeBlock({
  code,
  copy,
  prompt = false,
  primary = false,
  height,
}: CodeBlockProps) {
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
      await navigator.clipboard.writeText(copy ?? code);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  }

  // Clicking anywhere in the box copies too. A click that ends a text
  // selection is left alone, so part of a command can still be selected.
  function handleBoxClick() {
    if (window.getSelection()?.toString()) {
      return;
    }
    void handleCopy();
  }

  function handleButtonClick(event: MouseEvent) {
    event.stopPropagation();
    void handleCopy();
  }

  // Allow line breaks after a path "/" (not inside "://"), so a long URL
  // wraps at a path boundary.
  const parts = code.split(/(?<=[^/:]\/)(?=[^/])/);

  return (
    // The button is the control for keyboards and screen readers; the click
    // on the box is a shortcut for pointers.
    <div
      onClick={handleBoxClick}
      style={height === undefined ? undefined : { height }}
      className="flex cursor-pointer items-start gap-2 overflow-clip rounded-card border border-hairline bg-canvas-soft py-3 pr-2 pl-4 transition-[height,border-color] duration-200 ease-out hover:border-body"
    >
      <pre className="min-w-0 flex-1 whitespace-pre-wrap py-0.5 font-mono text-code-md text-ink [overflow-wrap:anywhere]">
        {prompt ? (
          <span aria-hidden="true" className="select-none text-body">
            ${" "}
          </span>
        ) : null}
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
        onClick={handleButtonClick}
        aria-label={copyButton.ariaLabel}
        className={`focus-ring -my-2 inline-flex min-h-11 shrink-0 items-center rounded-control px-3 font-mono text-button transition-colors duration-150 md:-my-1 md:min-h-8 ${
          primary
            ? "bg-shu text-canvas hover:bg-shu-hover"
            : "text-body hover:bg-hairline hover:text-ink"
        }`}
      >
        {copied ? copyButton.done : copyButton.idle}
      </button>
      <span className="sr-only" aria-live="polite">
        {copied ? copyButton.done : ""}
      </span>
    </div>
  );
}
