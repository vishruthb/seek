import InstallTabs from "@/components/InstallTabs";
import CodeBlock from "@/components/ui/CodeBlock";
import InlineText from "@/components/ui/InlineText";
import Section from "@/components/ui/Section";
import { install } from "@/content/site";

export default function Install() {
  return (
    <Section id="install" heading={install.heading}>
      <ol className="m-0 mt-12 list-none border-t border-hairline p-0">
        {install.steps.map((step, index) => (
          <li
            key={step.title}
            className="grid gap-4 border-b border-hairline py-8 lg:grid-cols-[1fr_2fr] lg:gap-16"
          >
            <div className="flex items-baseline gap-4">
              <span aria-hidden="true" className="font-mono text-code-md text-mute">
                {index + 1}
              </span>
              <h3 className="text-display-sm text-ink">{step.title}</h3>
            </div>
            <div className="min-w-0 space-y-4">
              {step.tabs ? (
                <InstallTabs tabs={step.tabs} label={install.tabsLabel} />
              ) : null}
              {step.code ? <CodeBlock code={step.code} /> : null}
              {step.text ? (
                <p className="text-body-md text-body">
                  <InlineText text={step.text} />
                </p>
              ) : null}
            </div>
          </li>
        ))}
      </ol>
    </Section>
  );
}
