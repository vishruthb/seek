import LiveSession from "@/components/LiveSession";
import Artwork from "@/components/ui/Artwork";
import CodeBlock from "@/components/ui/CodeBlock";
import HoverArrow from "@/components/ui/HoverArrow";
import InlineText from "@/components/ui/InlineText";
import SiteLink from "@/components/ui/SiteLink";
import Spinner from "@/components/ui/Spinner";
import { layoutLines, Rows } from "@/components/ui/term";
import Window from "@/components/ui/Window";
import {
  art,
  hero,
  heroAgent,
  heroSession,
  installCommand,
  type TermLine,
} from "@/content/site";

type TerminalProps = {
  // Pane widths in terminal columns.
  agentCols: number;
  seekCols: number;
  // Panes one above the other, both `seekCols` wide.
  stacked?: boolean;
  status: TermLine;
  className: string;
};

// One terminal, two panes: a coding agent at work, and seek answering a
// question beside it. Text does not reflow, so the hero renders this at
// three sizes and shows the one that fits.
function Terminal({ agentCols, seekCols, stacked = false, status, className }: TerminalProps) {
  const [composer] = layoutLines([heroSession.composer], seekCols);
  const [statusRow] = layoutLines([status], seekCols);
  const agentWidth = stacked ? seekCols : agentCols;

  return (
    <Window
      title={heroSession.title}
      label={heroSession.label}
      cols={stacked ? seekCols : [agentCols, seekCols]}
      floating
      flush
      className={`relative ${className}`}
    >
      <div className={stacked ? "" : "flex"}>
        <div className="shrink-0 px-4 py-3" style={{ width: `calc(${agentWidth}ch + 2rem)` }}>
          <Rows rows={layoutLines(heroAgent.lines, agentWidth)} />
          <div className="flex h-5 whitespace-pre">
            <Spinner frames={heroSession.spinner} />
            <span className="text-term-mute"> {heroAgent.running}</span>
          </div>
        </div>
        <div
          className={`min-w-0 flex-1 border-term-line px-4 py-3 ${stacked ? "border-t" : "border-l"}`}
        >
          <LiveSession
            marker={heroSession.marker}
            question={heroSession.question}
            searching={heroSession.searching}
            spinner={heroSession.spinner}
            answer={layoutLines(heroSession.answer, seekCols)}
            composer={composer}
            status={statusRow}
            cols={seekCols}
          />
        </div>
      </div>
    </Window>
  );
}

export default function Hero() {
  return (
    <section aria-labelledby="hero-heading" className="px-4 pt-12 pb-10 sm:px-6 md:pt-20">
      <div className="mx-auto max-w-page">
        {/* One centered column: the claim, then the command that acts on it. */}
        <div className="mx-auto flex max-w-3xl flex-col items-center text-center">
          <h1
            id="hero-heading"
            className="text-display-hero-sm text-balance text-ink md:text-display-lg lg:text-display-xl"
          >
            {hero.headline}
          </h1>
          <p className="mt-6 max-w-2xl text-body-lg text-body">
            <InlineText text={hero.lede} />
          </p>
          <div className="mt-8 w-full max-w-xl text-left">
            <CodeBlock code={installCommand} prompt primary />
          </div>
          <ul className="m-0 mt-3 flex list-none flex-wrap justify-center gap-x-4 p-0">
            {hero.links.map((link) => (
              <li key={link.href}>
                <SiteLink
                  href={link.href}
                  className="group focus-ring inline-flex min-h-11 items-center rounded-control px-3 font-mono text-button text-body transition-colors duration-150 hover:text-ink"
                >
                  {link.label}
                  <HoverArrow />
                </SiteLink>
              </li>
            ))}
          </ul>
        </div>

        <div className="relative mt-12 flex justify-center overflow-clip p-2 md:px-6 md:py-12 xl:py-14">
          <Artwork art={art.hero} priority className="object-[28%_50%] lg:object-center" />
          <Terminal
            agentCols={36}
            seekCols={36}
            stacked
            status={heroSession.statusNarrow}
            className="md:hidden"
          />
          <Terminal
            agentCols={76}
            seekCols={76}
            stacked
            status={heroSession.status}
            className="hidden md:block lg:hidden"
          />
          {/* Sized for a 1024px screen, then enlarged on wide ones. */}
          <Terminal
            agentCols={46}
            seekCols={64}
            status={heroSession.status}
            className="hidden lg:block xl:[zoom:1.15]"
          />
        </div>
      </div>
    </section>
  );
}
