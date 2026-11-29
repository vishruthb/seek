import InlineText from "@/components/ui/InlineText";
import { layoutLines, Rows } from "@/components/ui/term";
import Window from "@/components/ui/Window";
import { scrollback } from "@/content/site";

const COLS = 80;

// Text left, a plain window right.
export default function Scrollback() {
  return (
    <section aria-labelledby="scrollback-heading" className="px-4 py-24 sm:px-6">
      <div className="mx-auto grid max-w-page grid-cols-[minmax(0,1fr)] items-center gap-10 xl:grid-cols-[minmax(0,1fr)_auto] xl:gap-16">
        <div className="max-w-md">
          <h2 id="scrollback-heading" className="text-display-md text-balance text-ink">
            {scrollback.heading}
          </h2>
          <p className="mt-4 text-body-lg text-body">
            <InlineText text={scrollback.text} />
          </p>
        </div>
        {/* On narrow screens the window runs off the right edge and is clipped. */}
        <div className="-mr-4 min-w-0 overflow-clip sm:-mr-6 xl:mr-0">
          <Window title={scrollback.window.title} label={scrollback.window.label} cols={COLS}>
            <Rows rows={layoutLines(scrollback.window.lines, COLS)} />
          </Window>
        </div>
      </div>
    </section>
  );
}
