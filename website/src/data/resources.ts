/**
 * Medians measured on 2026-12-28 on an Apple M4 Pro with 48 GB of memory.
 * v0.7.0 is the last TypeScript release. The Go build is stripped, as in release.yml.
 */
export interface Measurement {
  readonly label: string;
  readonly unit: string;
  readonly before: number;
  readonly after: number;
  readonly change: string;
}

export const measurements: readonly Measurement[] = [
  { label: "Program size on disk", unit: "MB", before: 89.5, after: 46.1, change: "48% smaller" },
  { label: "Time to start the command", unit: "ms", before: 57, after: 19, change: "3 times faster" },
  { label: "Memory for each open terminal", unit: "MB", before: 96, after: 34, change: "64% less" },
];
