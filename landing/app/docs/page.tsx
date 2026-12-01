import type { Metadata } from "next";

import Blocks from "@/components/docs/Blocks";
import CopyPage from "@/components/docs/CopyPage";
import Toc from "@/components/docs/Toc";
import Footer from "@/components/Footer";
import Nav from "@/components/Nav";
import { docs, docsMeta } from "@/content/docs";
import { docsMarkdown } from "@/content/docsMarkdown";

export const metadata: Metadata = {
  title: docsMeta.title,
  description: docsMeta.description,
};

export default function DocsPage() {
  return (
    <>
      <Nav />
      <main className="px-4 pt-10 pb-24 sm:px-6 md:pt-12">
        <div className="mx-auto grid max-w-page gap-x-16 gap-y-8 lg:grid-cols-[13rem_minmax(0,1fr)]">
          <header className="max-w-3xl lg:col-start-2">
            {/* The copy button sits at the top right, level with the title. */}
            <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
              <h1 className="text-display-hero-sm text-ink md:text-display-lg">
                {docsMeta.heading}
              </h1>
              <CopyPage
                markdown={docsMarkdown()}
                idle={docsMeta.copy.idle}
                done={docsMeta.copy.done}
              />
            </div>
            <p className="mt-4 text-body-lg text-body">{docsMeta.lede}</p>
          </header>
          {/* The contents list follows the title on small screens and stays in
              view beside the text on wide ones. */}
          <Toc
            label={docsMeta.tocLabel}
            sections={docs.map((section) => ({ id: section.id, title: section.title }))}
          />
          <article className="min-w-0 max-w-3xl lg:col-start-2">
            {docs.map((section, index) => (
              <section
                key={section.id}
                aria-labelledby={section.id}
                className={index === 0 ? "" : "mt-16"}
              >
                <h2 id={section.id} className="scroll-mt-6 text-display-md text-ink">
                  {section.title}
                </h2>
                <Blocks blocks={section.blocks} />
              </section>
            ))}
          </article>
        </div>
      </main>
      <Footer />
    </>
  );
}
