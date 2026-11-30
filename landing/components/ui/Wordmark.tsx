// The brand mark: a small vermilion square, then the name in Diatype Mono.
export default function Wordmark({ text }: { text: string }) {
  return (
    <span className="inline-flex items-center gap-2 font-mono">
      <span aria-hidden="true" className="size-2.5 bg-shu" />
      {text}
    </span>
  );
}
