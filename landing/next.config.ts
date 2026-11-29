import type { NextConfig } from "next";

const configuredBasePath = (process.env.SEEK_BASE_PATH ?? "").trim();
const normalizedBasePath =
  configuredBasePath && configuredBasePath !== "/"
    ? configuredBasePath.replace(/\/+$/, "")
    : "";

const nextConfig: NextConfig = {
  output: "export",
  // Exposed so metadata icon URLs can carry the base path; Next does not
  // prefix those automatically.
  env: {
    NEXT_PUBLIC_BASE_PATH: normalizedBasePath,
  },
  ...(normalizedBasePath
    ? {
        basePath: normalizedBasePath,
        assetPrefix: `${normalizedBasePath}/`,
      }
    : {}),
  images: {
    unoptimized: true,
  },
  trailingSlash: true,
};

export default nextConfig;
