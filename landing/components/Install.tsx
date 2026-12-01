import InstallTabs from "@/components/InstallTabs";
import Artwork from "@/components/ui/Artwork";
import CodeBlock from "@/components/ui/CodeBlock";
import HoverArrow from "@/components/ui/HoverArrow";
import InlineText from "@/components/ui/InlineText";
import SiteLink from "@/components/ui/SiteLink";
import { art, install } from "@/content/site";

// Full-bleed band with a centered card. The steps are numbered because
// their order is real.
export default function Install() {
  return (
    <section
      id="install"
      aria-labelledby="install-heading"
      className="relative overflow-clip px-4 py-24 sm:px-6 lg:py-32"
    >
      <Artwork art={art.install} className="object-[62%_50%] md:object-center" />
      <div className="relative mx-auto max-w-6xl rounded-card border border-hairline bg-canvas p-4 shadow-window sm:p-6 md:p-10">
        <h2 id="install-heading" className="text-display-md text-ink">
          {install.heading}
        </h2>
        <div className="mt-6">
          <InstallTabs tabs={install.tabs} label={install.tabsLabel} />
        </div>
        <ol className="m-0 mt-10 grid list-none gap-x-6 gap-y-8 p-0 md:grid-cols-3">
          {install.steps.map((step, index) => (
            <li key={step.title} className="min-w-0 border-t border-hairline pt-5">
              <h3 className="flex gap-3 text-body-md font-medium text-ink">
                <span className="font-mono text-body">{index + 1}</span>
                {step.title}
              </h3>
              {step.code ? (
                <div className="mt-3">
                  <CodeBlock code={step.code} />
                </div>
              ) : null}
              {step.text ? (
                <p className="mt-3 text-body-sm text-body">
                  <InlineText text={step.text} />
                </p>
              ) : null}
            </li>
          ))}
        </ol>
        <SiteLink
          href={install.docs.href}
          className="group focus-ring mt-8 inline-flex min-h-11 items-center rounded-control font-mono text-body-sm text-body transition-colors duration-150 hover:text-ink md:min-h-8"
        >
          {install.docs.label}
          <HoverArrow />
        </SiteLink>
      </div>
    </section>
  );
}
