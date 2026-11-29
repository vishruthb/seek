import { Fragment } from "react";

import type { TerminalLine, TerminalTone } from "@/content/site";

// Full class names so Tailwind generates them.
const toneClass: Record<TerminalTone, string> = {
  default: "text-body-strong",
  strong: "text-ink",
  mute: "text-mute",
  command: "text-term-command",
  string: "text-term-string",
  cite: "text-term-cite",
};

type TerminalProps = {
  lines: TerminalLine[];
  label: string;
};

export default function Terminal({ lines, label }: TerminalProps) {
  return (
    <figure className="m-0 rounded-card border border-hairline bg-canvas-soft p-4">
      <figcaption className="sr-only">{label}</figcaption>
      <pre className="whitespace-pre-wrap font-mono text-code text-body-strong [overflow-wrap:anywhere]">
        {lines.map((line, lineIndex) => (
          <Fragment key={lineIndex}>
            {line.map((span, spanIndex) => (
              <span key={spanIndex} className={toneClass[span.tone]}>
                {span.text}
              </span>
            ))}
            {lineIndex < lines.length - 1 ? "\n" : null}
          </Fragment>
        ))}
      </pre>
    </figure>
  );
}
