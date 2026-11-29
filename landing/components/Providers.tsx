import InlineText from "@/components/ui/InlineText";
import Section from "@/components/ui/Section";
import { providers, providersSection } from "@/content/site";

export default function Providers() {
  return (
    <Section id="providers" heading={providersSection.heading}>
      <p className="mt-4 max-w-2xl text-body-lg text-body">
        <InlineText text={providersSection.note} />
      </p>
      <ul className="m-0 mt-12 grid list-none grid-cols-2 gap-4 p-0 lg:grid-cols-5">
        {providers.map((name) => (
          <li
            key={name}
            className="rounded-card border border-hairline bg-canvas-soft px-6 py-4 text-body-md text-ink"
          >
            {name}
          </li>
        ))}
      </ul>
    </Section>
  );
}
