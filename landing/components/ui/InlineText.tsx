// Renders a copy string from content/site.ts, turning `backtick` spans
// into inline code.
export default function InlineText({ text }: { text: string }) {
  const parts = text.split("`");
  return (
    <>
      {parts.map((part, index) =>
        index % 2 === 1 ? (
          <code
            key={index}
            className="whitespace-nowrap font-mono text-code-md text-body-strong"
          >
            {part}
          </code>
        ) : (
          part
        ),
      )}
    </>
  );
}
