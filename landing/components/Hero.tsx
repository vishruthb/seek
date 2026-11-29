import CodeBlock from "@/components/ui/CodeBlock";
import InlineText from "@/components/ui/InlineText";
import Terminal from "@/components/ui/Terminal";
import { hero, installCommand, terminalLabel, terminalLines } from "@/content/site";

const focusRing =
  "focus-visible:outline focus-visible:outline-1 focus-visible:outline-offset-2 focus-visible:outline-ink";

export default function Hero() {
  return (
    <section aria-labelledby="hero-heading" className="px-6 py-24">
      <div className="mx-auto grid max-w-page gap-12 lg:grid-cols-2 lg:items-center lg:gap-16">
        <div className="min-w-0">
          <h1
            id="hero-heading"
            className="text-display-hero-sm text-ink md:text-display-lg lg:text-display-xl"
          >
            {hero.headline}
          </h1>
          <p className="mt-6 max-w-xl text-body-lg text-body">
            <InlineText text={hero.lede} />
          </p>
          <div className="mt-8 max-w-xl">
            <CodeBlock code={installCommand} />
          </div>
          <div className="mt-6 flex flex-wrap gap-2.5">
            <a
              href={hero.primary.href}
              className={`inline-flex min-h-11 items-center rounded-control bg-ink px-4 py-2 text-button text-on-primary transition-colors duration-150 hover:bg-body-strong md:min-h-0 ${focusRing}`}
            >
              {hero.primary.label}
            </a>
            <a
              href={hero.secondary.href}
              className={`inline-flex min-h-11 items-center rounded-control bg-canvas px-4 py-2 text-button text-ink transition-colors duration-150 hover:bg-canvas-soft md:min-h-0 ${focusRing}`}
            >
              {hero.secondary.label}
            </a>
          </div>
        </div>
        <div className="min-w-0">
          <Terminal lines={terminalLines} label={terminalLabel} />
        </div>
      </div>
    </section>
  );
}
