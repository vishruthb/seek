import InlineText from "@/components/ui/InlineText";
import Section from "@/components/ui/Section";
import { features } from "@/content/site";

export default function Features() {
  return (
    <Section id="features" heading={features.heading}>
      <ul className="m-0 mt-12 grid list-none gap-6 p-0 md:grid-cols-2 lg:grid-cols-3">
        {features.items.map((item) => (
          <li
            key={item.title}
            className="rounded-card border border-hairline bg-canvas-soft p-6"
          >
            <h3 className="text-display-sm text-ink">{item.title}</h3>
            <p className="mt-2 text-body-md text-body">
              <InlineText text={item.text} />
            </p>
          </li>
        ))}
      </ul>
    </Section>
  );
}
