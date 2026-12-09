import SessionVideo from "@/components/SessionVideo";
import InlineText from "@/components/ui/InlineText";
import { context } from "@/content/site";

const COLS = 80;

// Split, reversed: a recording left, text right on wide screens.
export default function Context() {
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
        {/* Room for the offset block behind the window. */}
        <div className="min-w-0 pr-2 pb-2">
          <SessionVideo title={context.window.title} recording={context.recording} cols={COLS} />
        </div>
      </div>
    </section>
  );
}
