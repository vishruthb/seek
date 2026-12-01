// The brand mark, then the name in Diatype Mono. The mark is the seal: a
// shu square with a band in the page's light color a fifth of the way down,
// like the title band on a print. The favicon is the same shape.
export default function Wordmark({ text }: { text: string }) {
  return (
    <span className="inline-flex items-center gap-2.5 font-mono text-body-lg">
      <span aria-hidden="true" className="relative size-4 bg-shu">
        <span className="absolute inset-x-0 top-[3px] h-[3px] bg-seal-band" />
      </span>
      {text}
    </span>
  );
}
