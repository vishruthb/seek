import InlineText from "@/components/ui/InlineText";
import { features } from "@/content/site";

// A compact strip: hairline tops, no card backgrounds.
export default function Features() {
  return (
    <section aria-labelledby="features-heading" className="px-4 py-16 sm:px-6">
      <h2 id="features-heading" className="sr-only">
        {features.label}
      </h2>
      <ul className="m-0 mx-auto grid max-w-page list-none gap-x-8 gap-y-10 p-0 sm:grid-cols-2 lg:grid-cols-4">
        {features.items.map((item) => (
          <li key={item.title} className="border-t border-hairline pt-5">
            <h3 className="text-body-md font-medium text-ink">{item.title}</h3>
            <p className="mt-2 text-body-sm text-body">
              <InlineText text={item.text} />
            </p>
          </li>
        ))}
      </ul>
    </section>
  );
}
