import type { ReactNode } from "react";

type WindowProps = {
  title: string;
  label: string;
  // Width in terminal columns. Lines are wrapped to this width upstream;
  // on narrow screens the parent clips the window instead of reflowing it.
  // A list is the widths of side-by-side panes, which the children lay out
  // themselves (with `flush`).
  cols: number | number[];
  // The window sits over artwork, so its offset block is dark, not the
  // canvas block color.
  floating?: boolean;
  // Shrinks with its container instead of being clipped. For media, which
  // scales, unlike rows of text.
  fluid?: boolean;
  // Drops the body padding, for content that fills the window edge to edge.
  flush?: boolean;
  // A control shown at the right of the title bar.
  action?: ReactNode;
  className?: string;
  children: ReactNode;
};

// A terminal window. Always dark, in both color schemes. A flat block sits
// behind it, offset down and right.
export default function Window({
  title,
  label,
  cols,
  floating = false,
  fluid = false,
  flush = false,
  action,
  className = "",
  children,
}: WindowProps) {
  // Each pane has 2rem of padding; panes are 1px apart; the window has
  // two 1px borders.
  const panes = Array.isArray(cols) ? cols : [cols];
  const total = panes.reduce((sum, pane) => sum + pane, 0);
  const width = `calc(${total}ch + ${panes.length * 2}rem + ${panes.length + 1}px)`;
  return (
    <figure
      className={`m-0 overflow-clip rounded-window border border-term-line bg-term-bg font-mono text-term text-term-text ${
        fluid ? "max-w-full" : "shrink-0"
      } ${floating ? "shadow-window" : "shadow-block"} ${className}`}
      style={{ width }}
    >
      <figcaption className="sr-only">{label}</figcaption>
      <div className="relative flex h-8 items-center border-b border-term-line px-3">
        {/* Square, like everything else. */}
        <span aria-hidden="true" className="flex gap-1.5">
          <span className="size-2 bg-term-faint" />
          <span className="size-2 bg-term-faint" />
          <span className="size-2 bg-term-faint" />
        </span>
        <span
          aria-hidden="true"
          className="absolute inset-x-0 text-center text-caption text-term-mute"
        >
          {title}
        </span>
        {action ? <span className="relative ml-auto">{action}</span> : null}
      </div>
      <div className={flush ? "" : "px-4 py-3"}>{children}</div>
    </figure>
  );
}
