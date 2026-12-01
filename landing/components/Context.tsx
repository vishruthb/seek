import InlineText from "@/components/ui/InlineText";
import { layoutLines, Rows } from "@/components/ui/term";
import Window from "@/components/ui/Window";
import { context } from "@/content/site";

const COLS = 80;
const ROWS = 10;

// Split, reversed: the window left, text right on wide screens.
export default function Context() {
  const shot = context.window;
  return (
    <section aria-labelledby="context-heading" className="px-4 py-24 sm:px-6">
      <div className="mx-auto grid max-w-page grid-cols-[minmax(0,1fr)] items-center gap-10 xl:grid-cols-[auto_minmax(0,1fr)] xl:gap-16">
        <div className="max-w-md xl:order-last">
          <h2 id="context-heading" className="text-display-md text-balance text-ink">
            {context.heading}
          </h2>
          <p className="mt-4 text-body-lg text-body">
            <InlineText text={context.text} />
          </p>
        </div>
        {/* On narrow screens the window runs off the right edge and is clipped. */}
        <div className="-mr-4 min-w-0 overflow-clip pb-2 sm:-mr-6 xl:mr-0 xl:pr-2">
          <Window title={shot.title} label={shot.label} cols={COLS}>
            <Rows
              rows={layoutLines(shot.lines, COLS)}
              footer={layoutLines(shot.footer ?? [], COLS)}
              height={ROWS}
            />
          </Window>
        </div>
      </div>
    </section>
  );
}
