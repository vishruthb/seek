import type { Artwork as ArtworkData } from "@/content/site";

const basePath = process.env.NEXT_PUBLIC_BASE_PATH ?? "";

type ArtworkProps = {
  art: ArtworkData;
  // object-position classes chosen per use, so windows sit on calm areas.
  className: string;
  priority?: boolean;
};

// A print used as a background: decorative, so it has an empty alt. It sits
// a plane behind the windows: softened by .art-plate and washed in the page
// color by .art-wash (globals.css). Windows come later in the DOM, above both.
export default function Artwork({ art, className, priority = false }: ArtworkProps) {
  return (
    <>
      <img
        src={`${basePath}${art.src}`}
        alt=""
        width={art.width}
        height={art.height}
        loading={priority ? "eager" : "lazy"}
        fetchPriority={priority ? "high" : undefined}
        decoding="async"
        className={`art-plate absolute inset-0 h-full w-full object-cover ${className}`}
      />
      <div aria-hidden="true" className="art-wash absolute inset-0" />
    </>
  );
}
