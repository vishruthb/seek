import InlineText from "@/components/ui/InlineText";
import { layoutLines, Rows } from "@/components/ui/term";
import Window from "@/components/ui/Window";
import { usage } from "@/content/site";

const COLS = 80;
const ROWS = 24;

// Text left, the full-screen reader right.
export default function Usage() {
  const reader = usage.window;
  return (
    <section aria-labelledby="usage-heading" className="px-4 py-24 sm:px-6">
      <div className="mx-auto grid max-w-page grid-cols-[minmax(0,1fr)] items-center gap-10 xl:grid-cols-[minmax(0,1fr)_auto] xl:gap-16">
        <div className="max-w-md">
          <h2 id="usage-heading" className="text-display-md text-balance text-ink">
            {usage.heading}
          </h2>
          <p className="mt-4 text-body-lg text-body">
            <InlineText text={usage.text} />
          </p>
        </div>
        {/* On narrow screens the window runs off the right edge and is clipped. */}
        <div className="-mr-4 min-w-0 overflow-clip sm:-mr-6 xl:mr-0">
          <Window title={reader.title} label={reader.label} cols={COLS}>
            <Rows
              rows={layoutLines(reader.lines, COLS)}
              footer={layoutLines(reader.footer ?? [], COLS)}
              height={ROWS}
            />
          </Window>
        </div>
      </div>
    </section>
  );
}
