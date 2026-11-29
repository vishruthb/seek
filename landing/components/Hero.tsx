import LiveSession from "@/components/LiveSession";
import Artwork from "@/components/ui/Artwork";
import CodeBlock from "@/components/ui/CodeBlock";
import InlineText from "@/components/ui/InlineText";
import { layoutLines, Rows } from "@/components/ui/term";
import Window from "@/components/ui/Window";
import { art, hero, heroReader, heroSession, installCommand } from "@/content/site";

// Window sizes in terminal columns and rows.
const READER_COLS = 100;
const READER_ROWS = 22;
const SESSION_COLS = 80;

const buttonBase =
  "focus-ring inline-flex min-h-11 items-center rounded-control px-4 py-2 text-button transition-colors duration-150 md:min-h-0";

export default function Hero() {
  const [composer] = layoutLines([heroSession.composer], SESSION_COLS);
  const [status] = layoutLines([heroSession.status], SESSION_COLS);

  return (
    <section aria-labelledby="hero-heading" className="px-4 pt-10 pb-8 sm:px-6 md:pt-12">
      <div className="mx-auto max-w-page">
        <div className="grid gap-8 lg:grid-cols-[minmax(0,7fr)_minmax(0,5fr)] lg:items-end lg:gap-16">
          <h1
            id="hero-heading"
            className="text-display-hero-sm text-ink md:text-display-lg lg:text-display-xl"
          >
            {hero.headline}
          </h1>
          <div className="min-w-0">
            <p className="text-body-lg text-body">
              <InlineText text={hero.lede} />
            </p>
            <div className="mt-6">
              <CodeBlock code={installCommand} />
            </div>
            <div className="mt-4 flex flex-wrap gap-3">
              <a
                href={hero.primary.href}
                className={`${buttonBase} bg-shu text-canvas hover:bg-shu-hover`}
              >
                {hero.primary.label}
              </a>
              <a
                href={hero.secondary.href}
                className={`${buttonBase} border border-hairline text-ink hover:bg-canvas-soft`}
              >
                {hero.secondary.label}
              </a>
            </div>
          </div>
        </div>

        {/* Windows keep their size; the panel crops them on narrow screens. */}
        <div className="relative mt-10 h-[560px] overflow-clip rounded-window md:h-[640px] lg:aspect-[16/10] lg:h-auto">
          {/* On wide panels the whole print shows; the slight scale trims the
              scan's paper corners above the blue band. */}
          <Artwork
            art={art.hero}
            priority
            className="object-[28%_50%] lg:origin-bottom lg:scale-[1.03] lg:object-center"
          />
          <Window
            title={heroReader.title}
            label={heroReader.label}
            cols={READER_COLS}
            floating
            className="absolute left-4 top-4 md:left-10 md:top-10"
          >
            <Rows
              rows={layoutLines(heroReader.lines, READER_COLS)}
              footer={layoutLines(heroReader.footer ?? [], READER_COLS)}
              height={READER_ROWS}
            />
          </Window>
          <Window
            title={heroSession.title}
            label={heroSession.label}
            cols={SESSION_COLS}
            floating
            className="absolute left-8 top-52 md:top-auto md:right-10 md:bottom-16 md:left-auto"
          >
            <LiveSession
              marker={heroSession.marker}
              question={heroSession.question}
              searching={heroSession.searching}
              spinner={heroSession.spinner}
              answer={layoutLines(heroSession.answer, SESSION_COLS)}
              composer={composer}
              status={status}
            />
          </Window>
        </div>
      </div>
    </section>
  );
}
