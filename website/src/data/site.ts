export const repositoryUrl = "https://github.com/MartinAndreev/conduit";
export const releasesUrl = `${repositoryUrl}/releases`;
export const latestReleaseUrl = `${releasesUrl}/latest`;
export const licenseUrl = `${repositoryUrl}/blob/main/LICENSE.md`;

export const navigation = [
  { label: "Docs", path: "docs/" },
  { label: "Roadmap", path: "roadmap/" },
  { label: "Releases", path: "releases/" },
] as const;
