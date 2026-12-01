import Link from "next/link";
import type { ReactNode } from "react";

type SiteLinkProps = {
  href: string;
  className?: string;
  children: ReactNode;
};

// A link from the content files. Paths starting with "/" are pages on this
// site and go through next/link, which adds the base path; anything else is
// a plain anchor.
export default function SiteLink({ href, className, children }: SiteLinkProps) {
  if (href.startsWith("/")) {
    return (
      <Link href={href} className={className}>
        {children}
      </Link>
    );
  }
  return (
    <a href={href} className={className}>
      {children}
    </a>
  );
}
