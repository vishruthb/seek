import InlineText from "@/components/ui/InlineText";
import { layoutLines, Rows } from "@/components/ui/term";
import Window from "@/components/ui/Window";
import { providers, providerSection } from "@/content/site";

const COLS = 80;
const ROWS = 11;

// Split, reversed: the picker window left, text right on wide screens.
export default function Providers() {
  const picker = providerSection.window;
  return (
    <section aria-labelledby="providers-heading" className="px-4 py-24 sm:px-6">
      <div className="mx-auto grid max-w-page grid-cols-[minmax(0,1fr)] items-center gap-10 xl:grid-cols-[auto_minmax(0,1fr)] xl:gap-16">
        <div className="max-w-lg xl:order-last">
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
        <div className="-mr-4 min-w-0 overflow-clip sm:-mr-6 xl:mr-0">
          <Window title={picker.title} label={picker.label} cols={COLS}>
            <Rows
              rows={layoutLines(picker.lines, COLS)}
              footer={layoutLines(picker.footer ?? [], COLS)}
              height={ROWS}
            />
          </Window>
        </div>
      </div>
    </section>
  );
}
