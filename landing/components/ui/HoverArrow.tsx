// A chevron after a link's text that becomes an arrow while the link is
// hovered or focused: the tip slides right and a shaft appears behind it.
// The link needs the `group` class. Sized in em, so it is as tall as the
// text's lowercase letters at any font size, and drawn with square ends.
export default function HoverArrow() {
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 12 10"
      className="ml-[0.45em] h-[0.62em] w-[0.744em] shrink-0 overflow-visible"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
      strokeLinecap="square"
      strokeLinejoin="miter"
    >
      <path
        d="M1 5h6"
        className="opacity-0 transition-opacity duration-150 group-hover:opacity-100 group-focus-visible:opacity-100"
      />
      <path
        d="M2 1l4 4-4 4"
        className="transition-transform duration-150 group-hover:translate-x-[3px] group-focus-visible:translate-x-[3px]"
      />
    </svg>
  );
}
