import type { Artwork as ArtworkData } from "@/content/site";

const basePath = process.env.NEXT_PUBLIC_BASE_PATH ?? "";

type ArtworkProps = {
  art: ArtworkData;
  // object-position classes chosen per use, so windows sit on calm areas.
  className: string;
  priority?: boolean;
};

// A print used as a background: decorative, so it has an empty alt.
export default function Artwork({ art, className, priority = false }: ArtworkProps) {
  return (
    <img
      src={`${basePath}${art.src}`}
      alt=""
      width={art.width}
      height={art.height}
      loading={priority ? "eager" : "lazy"}
      fetchPriority={priority ? "high" : undefined}
      decoding="async"
      className={`absolute inset-0 h-full w-full object-cover ${className}`}
    />
  );
}
