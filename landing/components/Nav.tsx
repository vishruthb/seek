import Link from "next/link";

import GitHubIcon from "@/components/ui/GitHubIcon";
import Wordmark from "@/components/ui/Wordmark";
import { links, nav } from "@/content/site";

const navLinkClass =
  "focus-ring inline-flex min-h-11 items-center rounded-control px-2.5 py-1 text-body-sm-strong text-body transition-colors duration-150 hover:bg-canvas-soft hover:text-ink md:min-h-0";

export default function Nav() {
  return (
    <header className="px-4 py-3 sm:px-6">
      <nav className="mx-auto flex max-w-page items-center justify-between gap-4">
        <Link
          href="/"
          aria-label={nav.homeLabel}
          className="focus-ring inline-flex min-h-11 items-center rounded-control text-body-md text-ink md:min-h-9"
        >
          <Wordmark text={nav.wordmark} />
        </Link>
        {/* The negative margin puts the GitHub glyph, not its box, on the
            page's right text line. */}
        <ul className="m-0 -mr-3 flex list-none items-center gap-1 p-0 md:-mr-2">
          {nav.links.map((link) => (
            <li key={link.href}>
              <a href={link.href} className={navLinkClass}>
                {link.label}
              </a>
            </li>
          ))}
          <li>
            <a
              href={links.github}
              aria-label={nav.githubLabel}
              className="focus-ring inline-flex h-11 w-11 items-center justify-center rounded-control text-body transition-colors duration-150 hover:bg-canvas-soft hover:text-ink md:h-9 md:w-9"
            >
              <GitHubIcon />
            </a>
          </li>
        </ul>
      </nav>
    </header>
  );
}
