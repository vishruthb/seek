import Wordmark from "@/components/ui/Wordmark";
import { footer } from "@/content/site";

export default function Footer() {
  return (
    <footer className="px-4 py-10 text-body-sm text-body sm:px-6">
      <div className="mx-auto flex max-w-page flex-wrap items-center justify-between gap-x-8 gap-y-4">
        <span className="text-ink">
          <Wordmark text={footer.wordmark} />
        </span>
        <ul className="m-0 flex list-none flex-wrap gap-6 p-0">
          {footer.links.map((link) => (
            <li key={link.href}>
              <a
                href={link.href}
                className="focus-ring inline-flex min-h-11 items-center rounded-control transition-colors duration-150 hover:text-ink md:min-h-0"
              >
                {link.label}
              </a>
            </li>
          ))}
        </ul>
      </div>
      <p className="mx-auto mt-6 max-w-page">{footer.credit}</p>
    </footer>
  );
}
