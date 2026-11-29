import { footer } from "@/content/site";

export default function Footer() {
  return (
    <footer className="border-t border-hairline px-6 py-12 text-body-sm text-body">
      <div className="mx-auto flex max-w-page flex-wrap items-center justify-between gap-4">
        <span className="font-mono">{footer.wordmark}</span>
        <ul className="m-0 flex list-none flex-wrap gap-6 p-0">
          {footer.links.map((link) => (
            <li key={link.href}>
              <a
                href={link.href}
                className="inline-flex min-h-11 items-center rounded-control transition-colors duration-150 hover:text-ink focus-visible:outline focus-visible:outline-1 focus-visible:outline-offset-2 focus-visible:outline-ink md:min-h-0"
              >
                {link.label}
              </a>
            </li>
          ))}
        </ul>
      </div>
    </footer>
  );
}
