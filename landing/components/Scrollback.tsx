import SessionVideo from "@/components/SessionVideo";
import InlineText from "@/components/ui/InlineText";
import { scrollback } from "@/content/site";

const COLS = 80;

// Text left, a recorded session right.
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
        <div className="min-w-0">
          <SessionVideo title={scrollback.title} recording={scrollback.recording} cols={COLS} />
        </div>
      </div>
    </section>
  );
}
