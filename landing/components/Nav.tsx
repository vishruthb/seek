import Link from "next/link";

import GitHubIcon from "@/components/ui/GitHubIcon";
import { links, nav } from "@/content/site";

const navLinkClass =
  "inline-flex min-h-11 items-center rounded-control px-2.5 py-1 text-body-sm-strong text-body transition-colors duration-150 hover:bg-canvas-soft hover:text-ink focus-visible:outline focus-visible:outline-1 focus-visible:outline-offset-2 focus-visible:outline-ink md:min-h-0";

export default function Nav() {
  return (
    <header className="bg-canvas px-6 py-2.5">
      <nav className="mx-auto flex max-w-page items-center justify-between gap-4">
        <Link
          href="/"
          className="inline-flex min-h-11 min-w-11 items-center rounded-control font-mono text-body-md text-ink focus-visible:outline focus-visible:outline-1 focus-visible:outline-offset-2 focus-visible:outline-ink md:min-h-9"
        >
          {nav.wordmark}
        </Link>
        <ul className="m-0 flex list-none items-center gap-1 p-0">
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
              className="inline-flex h-11 w-11 items-center justify-center rounded-full text-body transition-colors duration-150 hover:bg-canvas-soft hover:text-ink focus-visible:outline focus-visible:outline-1 focus-visible:outline-offset-2 focus-visible:outline-ink md:h-9 md:w-9"
            >
              <GitHubIcon />
            </a>
          </li>
        </ul>
      </nav>
    </header>
  );
}
