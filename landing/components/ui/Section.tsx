import { ReactNode } from "react";

type SectionProps = {
  id: string;
  heading: string;
  children: ReactNode;
};

export default function Section({ id, heading, children }: SectionProps) {
  return (
    <section
      id={id}
      aria-labelledby={`${id}-heading`}
      className="border-t border-hairline px-6 py-24"
    >
      <div className="mx-auto max-w-page">
        <h2 id={`${id}-heading`} className="text-display-md text-ink">
          {heading}
        </h2>
        {children}
      </div>
    </section>
  );
}
