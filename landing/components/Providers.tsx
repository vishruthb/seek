import SessionVideo from "@/components/SessionVideo";
import InlineText from "@/components/ui/InlineText";
import { providers, providerSection } from "@/content/site";

const COLS = 80;

// Text left, a recording of the model picker right.
export default function Providers() {
  return (
    <section aria-labelledby="providers-heading" className="px-4 py-24 sm:px-6">
      <div className="mx-auto grid max-w-page grid-cols-[minmax(0,1fr)] items-center gap-10 xl:grid-cols-[minmax(0,1fr)_auto] xl:gap-16">
        <div className="max-w-lg">
          <h2 id="providers-heading" className="text-display-md text-balance text-ink">
            {providerSection.heading}
          </h2>
          <p className="mt-4 text-body-lg text-body">
            <InlineText text={providerSection.text} />
          </p>
          <ul
            aria-label={providerSection.listLabel}
            className="m-0 mt-6 flex list-none flex-wrap gap-x-5 gap-y-2 p-0 font-mono text-code-md text-ink"
          >
            {providers.map((name) => (
              <li key={name}>{name}</li>
            ))}
          </ul>
        </div>
        {/* Room for the offset block behind the window. */}
        <div className="min-w-0 pr-2 pb-2">
          <SessionVideo title={providerSection.window.title} recording={providerSection.recording} cols={COLS} />
        </div>
      </div>
    </section>
  );
}
