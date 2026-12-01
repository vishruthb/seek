import InlineText from "@/components/ui/InlineText";
import { layoutLines, Rows } from "@/components/ui/term";
import Window from "@/components/ui/Window";
import { settings } from "@/content/site";

const COLS = 80;

// Split, reversed: the settings panel left, text right on wide screens.
export default function Settings() {
  const panel = settings.window;
  return (
    <section aria-labelledby="settings-heading" className="px-4 py-24 sm:px-6">
      <div className="mx-auto grid max-w-page grid-cols-[minmax(0,1fr)] items-center gap-10 xl:grid-cols-[auto_minmax(0,1fr)] xl:gap-16">
        <div className="max-w-md xl:order-last">
          <h2 id="settings-heading" className="text-display-md text-balance text-ink">
            {settings.heading}
          </h2>
          <p className="mt-4 text-body-lg text-body">
            <InlineText text={settings.text} />
          </p>
        </div>
        <div className="-mr-4 min-w-0 overflow-clip sm:-mr-6 xl:mr-0">
          <Window title={panel.title} label={panel.label} cols={COLS}>
            <Rows rows={layoutLines(panel.lines, COLS)} />
          </Window>
        </div>
      </div>
    </section>
  );
}
