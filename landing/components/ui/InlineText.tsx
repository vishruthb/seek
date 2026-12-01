// Renders a copy string from the content files. A `backtick` span becomes
// inline code and a [label](url) span becomes a link; everything else is
// plain text.
const TOKEN = /(`[^`]+`|\[[^\]]+\]\([^)\s]+\))/;
const LINK = /^\[([^\]]+)\]\(([^)\s]+)\)$/;

export default function InlineText({ text }: { text: string }) {
  return (
    <>
      {text.split(TOKEN).map((part, index) => {
        if (part.startsWith("`") && part.endsWith("`") && part.length > 1) {
          return (
            <code key={index} className="whitespace-nowrap font-mono text-code-md text-inline-code">
              {part.slice(1, -1)}
            </code>
          );
        }
        const link = LINK.exec(part);
        if (link) {
          return (
            <a
              key={index}
              href={link[2]}
              className="focus-ring rounded-control text-ink underline decoration-hairline underline-offset-4 transition-colors duration-150 hover:decoration-ink"
            >
              {link[1]}
            </a>
          );
        }
        return part;
      })}
    </>
  );
}
