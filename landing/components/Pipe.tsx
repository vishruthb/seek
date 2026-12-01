import Artwork from "@/components/ui/Artwork";
import InlineText from "@/components/ui/InlineText";
import { layoutLines, Rows } from "@/components/ui/term";
import Window from "@/components/ui/Window";
import { art, pipe } from "@/content/site";

const COLS = 80;

// Full-bleed band: the print behind, the window centered over the river.
export default function Pipe() {
  return (
    <section
      aria-labelledby="pipe-heading"
      className="relative overflow-clip px-4 py-24 sm:px-6 lg:py-32"
    >
      <Artwork art={art.pipe} className="object-[34%_50%] md:object-center" />
      {/* As wide as the window from sm up, so the plate lines up with it. */}
      <div className="relative mx-auto flex w-full flex-col items-start sm:w-max">
        <div className="max-w-md rounded-card border border-hairline bg-canvas p-6 shadow-window">
          <h2 id="pipe-heading" className="text-display-md text-balance text-ink">
            {pipe.heading}
          </h2>
          <p className="mt-3 text-body-md text-body">
            <InlineText text={pipe.text} />
          </p>
        </div>
        <Window
          title={pipe.window.title}
          label={pipe.window.label}
          cols={COLS}
          floating
          className="mt-4"
        >
          <Rows rows={layoutLines(pipe.window.lines, COLS)} />
        </Window>
      </div>
    </section>
  );
}
