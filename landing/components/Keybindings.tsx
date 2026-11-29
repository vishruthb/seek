import { Fragment } from "react";

import { keybindings } from "@/content/site";

export default function Keybindings() {
  return (
    <section aria-labelledby="keybindings-heading" className="px-4 py-24 sm:px-6">
      <div className="mx-auto grid max-w-page gap-10 lg:grid-cols-[minmax(0,1fr)_minmax(0,3fr)] lg:gap-16">
        <h2 id="keybindings-heading" className="text-display-md text-ink">
          {keybindings.heading}
        </h2>
        <div className="grid gap-x-12 gap-y-10 sm:grid-cols-2">
          {keybindings.groups.map((group) => (
            <div key={group.name}>
              <h3 className="text-body-sm-strong text-ink">{group.name}</h3>
              {/* One key-column width for every group, so the actions line up. */}
              <dl className="m-0 mt-3 grid grid-cols-[6rem_minmax(0,1fr)] items-start gap-x-4 gap-y-2">
                {group.rows.map((row) => (
                  <Fragment key={row.keys.join(" ")}>
                    <dt className="flex flex-wrap items-center gap-1">
                      {row.keys.map((key, index) => (
                        <Fragment key={key}>
                          {index > 0 ? (
                            <span className="text-caption text-body">{keybindings.separator}</span>
                          ) : null}
                          <kbd className="inline-flex h-6 min-w-6 items-center justify-center rounded-control border border-hairline px-1.5 font-mono text-caption text-ink">
                            {key}
                          </kbd>
                        </Fragment>
                      ))}
                    </dt>
                    <dd className="m-0 pt-0.5 text-body-sm text-body">{row.action}</dd>
                  </Fragment>
                ))}
              </dl>
            </div>
          ))}
        </div>
      </div>
    </section>
  );
}
