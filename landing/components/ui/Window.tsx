import type { ReactNode } from "react";

type WindowProps = {
  title: string;
  label: string;
  // Width in terminal columns. Lines are wrapped to this width upstream;
  // on narrow screens the parent clips the window instead of reflowing it.
  cols: number;
  // One soft shadow, only for windows that float over artwork.
  floating?: boolean;
  className?: string;
  children: ReactNode;
};

// A terminal window. Always dark, in both color schemes.
export default function Window({
  title,
  label,
  cols,
  floating = false,
  className = "",
  children,
}: WindowProps) {
  return (
    <figure
      className={`m-0 shrink-0 overflow-clip rounded-window border border-term-line bg-term-bg font-mono text-term text-term-text ${
        floating ? "shadow-window" : ""
      } ${className}`}
      // 2rem of body padding plus the two 1px borders.
      style={{ width: `calc(${cols}ch + 2rem + 2px)` }}
    >
      <figcaption className="sr-only">{label}</figcaption>
      <div
        aria-hidden="true"
        className="relative flex h-8 items-center border-b border-term-line px-3"
      >
        <span className="flex gap-1.5">
          <span className="size-2 rounded-full bg-term-faint" />
          <span className="size-2 rounded-full bg-term-faint" />
          <span className="size-2 rounded-full bg-term-faint" />
        </span>
        <span className="absolute inset-x-0 text-center text-caption text-term-mute">
          {title}
        </span>
      </div>
      <div className="px-4 py-3">{children}</div>
    </figure>
  );
}
