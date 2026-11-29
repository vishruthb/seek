import type { ReactNode } from "react";

import type { TermLine, TermSpan, TermTone } from "@/content/site";

// One rendered terminal row. `right` is pinned to the right edge.
export type TermRow = {
  left: TermSpan[];
  right?: TermSpan[];
};

// Full class names so Tailwind generates them.
const toneClass: Record<TermTone, string> = {
  mute: "text-term-mute",
  strong: "font-medium",
  accent: "text-term-shu",
  brand: "font-medium text-term-shu",
  code: "text-term-kihada",
};

const cursorClass = "bg-term-shu text-term-bg";

// Word-wraps a line to `cols` columns the way a terminal renderer does.
// A word may span several tones (`pprof.Lookup(...)` then "."), so the
// line is split into words first and never broken inside one.
function wrap(spans: TermSpan[], cols: number): TermSpan[][] {
  const words: { pieces: TermSpan[]; width: number; space: boolean }[] = [];
  for (const span of spans) {
    for (const text of span.text.match(/\s+|\S+/g) ?? []) {
      const space = /^\s/.test(text);
      const last = words[words.length - 1];
      if (last && last.space === space) {
        last.pieces.push({ text, tone: span.tone });
        last.width += text.length;
      } else {
        words.push({ pieces: [{ text, tone: span.tone }], width: text.length, space });
      }
    }
  }

  const rows: TermSpan[][] = [[]];
  let width = 0;
  for (const word of words) {
    if (!word.space && width > 0 && width + word.width > cols) {
      const row = rows[rows.length - 1];
      while (row.length && /^\s+$/.test(row[row.length - 1].text)) row.pop();
      rows.push([]);
      width = 0;
    }
    if (word.space && width === 0 && rows.length > 1) continue;
    rows[rows.length - 1].push(...word.pieces);
    width += word.width;
  }
  return rows;
}

export function layoutLines(lines: TermLine[], cols: number): TermRow[] {
  return lines.flatMap((line) =>
    Array.isArray(line)
      ? wrap(line, cols).map((left) => ({ left }))
      : [{ left: line.left, right: line.right }],
  );
}

function rowLength(spans: TermSpan[]) {
  return spans.reduce((total, span) => total + span.text.length, 0);
}

function Spans({ spans, cursor }: { spans: TermSpan[]; cursor?: number }) {
  let column = 0;
  const out = spans.map((span, index) => {
    const tone = span.tone ? toneClass[span.tone] : undefined;
    const start = column;
    column += span.text.length;
    if (cursor === undefined || cursor < start || cursor >= column) {
      return (
        <span key={index} className={tone}>
          {span.text}
        </span>
      );
    }
    const at = cursor - start;
    return (
      <span key={index} className={tone}>
        {span.text.slice(0, at)}
        <span className={cursorClass}>{span.text[at]}</span>
        {span.text.slice(at + 1)}
      </span>
    );
  });
  return (
    <>
      {out}
      {cursor !== undefined && cursor >= column ? <span className={cursorClass}> </span> : null}
    </>
  );
}

type RowProps = {
  row: TermRow;
  // Column of the block cursor; at or past the end it sits after the text.
  cursor?: number;
  className?: string;
  children?: ReactNode;
};

export function Row({ row, cursor, className = "", children }: RowProps) {
  return (
    <div className={`relative flex h-5 justify-between gap-4 overflow-clip whitespace-pre ${className}`}>
      <span>
        <Spans spans={row.left} cursor={cursor} />
      </span>
      {row.right ? (
        <span>
          <Spans spans={row.right} />
        </span>
      ) : null}
      {children}
    </div>
  );
}

export function endOf(row: TermRow) {
  return rowLength(row.left);
}

type RowsProps = {
  rows: TermRow[];
  footer?: TermRow[];
  // Total height in rows; blank rows go between `rows` and `footer`.
  height?: number;
};

export function Rows({ rows, footer = [], height }: RowsProps) {
  const gap = Math.max(0, (height ?? 0) - rows.length - footer.length);
  return (
    <div>
      {rows.map((row, index) => (
        <Row key={index} row={row} />
      ))}
      {/* 1.25rem is the h-5 row height. */}
      {gap ? <div style={{ height: `${gap * 1.25}rem` }} /> : null}
      {footer.map((row, index) => (
        <Row key={`footer-${index}`} row={row} />
      ))}
    </div>
  );
}
