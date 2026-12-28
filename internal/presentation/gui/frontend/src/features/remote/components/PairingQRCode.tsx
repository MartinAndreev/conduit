import { useMemo } from 'react';
import { encode } from 'uqr';

export interface PairingQRCodeProps {
  /** URL or token string to encode as a QR code. */
  value: string;
  /** Rendered width and height in CSS pixels. */
  size?: number;
  /** Accessible label describing what scanning the QR code does. */
  label?: string;
  /** Optional caption shown underneath the QR code. */
  caption?: string;
}

/**
 * Pure-React SVG QR code renderer backed by `uqr`.
 * Uses a high-contrast white quiet zone so phone cameras scan reliably in dark themes.
 */
export function PairingQRCode({
  value,
  size = 152,
  label = 'Mobile pairing QR code',
  caption,
}: PairingQRCodeProps) {
  const qr = useMemo(() => {
    const trimmed = value.trim();
    if (!trimmed) return null;
    const encoded = encode(trimmed, { ecc: 'M', border: 2 });
    const parts: string[] = [];
    for (let y = 0; y < encoded.size; y++) {
      const row = encoded.data[y];
      for (let x = 0; x < encoded.size; x++) {
        if (row[x]) {
          parts.push(`M${x},${y}h1v1h-1z`);
        }
      }
    }
    return {
      viewBox: `0 0 ${encoded.size} ${encoded.size}`,
      path: parts.join(''),
    };
  }, [value]);

  if (!qr) return null;

  return (
    <div className="inline-flex flex-col items-center gap-1.5">
      <div className="rounded-xl border border-border/60 bg-white p-2.5 shadow-sm">
        <svg
          role="img"
          aria-label={label}
          width={size}
          height={size}
          viewBox={qr.viewBox}
          shapeRendering="crispEdges"
          className="block"
        >
          <rect width="100%" height="100%" fill="#ffffff" />
          <path d={qr.path} fill="#09090b" />
        </svg>
      </div>
      {caption && (
        <span className="text-[10.5px] text-muted-foreground text-center max-w-[176px]">
          {caption}
        </span>
      )}
    </div>
  );
}
