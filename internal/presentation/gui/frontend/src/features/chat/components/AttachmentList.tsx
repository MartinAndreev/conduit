import { useEffect, useState } from 'react';
import { createPortal } from 'react-dom';
import { useQuery } from '@tanstack/react-query';
import { FileText, Image as ImageIcon, Maximize2, Paperclip, X } from 'lucide-react';
import type { DaemonTransport } from '@/shared/api/http';
import type { AttachmentDTO } from '@/shared/api/types';

function blobToDataURL(blob: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onerror = () => reject(new Error('Failed to decode attachment'));
    reader.onload = () => resolve(typeof reader.result === 'string' ? reader.result : '');
    reader.readAsDataURL(blob);
  });
}

function isImageAttachment(att: AttachmentDTO): boolean {
  const mt = (att.media_type || '').toLowerCase();
  if (mt.startsWith('image/')) return true;
  return /\.(png|jpe?g|gif|webp|bmp|svg)$/i.test(att.file_name || '');
}

interface ImageAttachmentThumbnailProps {
  att: AttachmentDTO;
  transport?: DaemonTransport | null;
  onOpenLightbox: (src: string, att: AttachmentDTO) => void;
}

function ImageAttachmentThumbnail({ att, transport, onOpenLightbox }: ImageAttachmentThumbnailProps) {
  const query = useQuery({
    queryKey: ['chat-attachment-image', att.id],
    enabled: Boolean(transport),
    staleTime: Infinity,
    gcTime: 30 * 60 * 1000,
    queryFn: async () => {
      const blob = await transport!.fetchBlob(`/api/v1/attachments/${encodeURIComponent(att.id)}`);
      return blobToDataURL(blob);
    },
  });

  const sizeKb = Math.max(1, Math.round(att.size_bytes / 1024));

  if (!query.data) {
    return (
      <span className="inline-flex items-center gap-1.5 rounded border border-border bg-secondary/60 px-2 py-1 text-[11px] text-muted-foreground">
        <ImageIcon className="h-3.5 w-3.5 text-violet-400/80" />
        <span className="text-foreground/90 max-w-[200px] truncate">{att.file_name}</span>
        <span className="font-mono text-[10px]">{sizeKb}KB</span>
      </span>
    );
  }

  return (
    <button
      type="button"
      onClick={() => onOpenLightbox(query.data!, att)}
      className="group/thumb relative block overflow-hidden rounded-lg border border-border/80 bg-black/25 text-left transition-colors hover:border-primary/50 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring cursor-pointer"
      title={`Open ${att.file_name}`}
    >
      <img
        src={query.data}
        alt={att.file_name}
        className="block max-h-52 max-w-[320px] object-contain bg-black/30"
      />
      <div className="flex items-center justify-between gap-2 border-t border-border/60 bg-panel/85 px-2 py-1 text-[10.5px] text-muted-foreground">
        <span className="truncate max-w-[220px] text-foreground/90">{att.file_name}</span>
        <span className="font-mono text-[10px] shrink-0">{sizeKb}KB</span>
      </div>
      <span className="pointer-events-none absolute right-2 top-2 inline-flex h-6 w-6 items-center justify-center rounded-md bg-black/70 text-white opacity-0 transition-opacity group-hover/thumb:opacity-100">
        <Maximize2 className="h-3.5 w-3.5" />
      </span>
    </button>
  );
}

export interface AttachmentListProps {
  attachments: AttachmentDTO[];
  transport?: DaemonTransport | null;
}

export function AttachmentList({ attachments, transport }: AttachmentListProps) {
  const [lightbox, setLightbox] = useState<{ src: string; att: AttachmentDTO } | null>(null);

  useEffect(() => {
    if (!lightbox) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setLightbox(null);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [lightbox]);

  const images = attachments.filter(isImageAttachment);
  const files = attachments.filter((a) => !isImageAttachment(a));

  return (
    <>
      {images.length > 0 && (
        <div className="flex flex-wrap items-start gap-2">
          {images.map((att) => (
            <ImageAttachmentThumbnail
              key={att.id}
              att={att}
              transport={transport}
              onOpenLightbox={(src, a) => setLightbox({ src, att: a })}
            />
          ))}
        </div>
      )}

      {files.length > 0 && (
        <div className="flex flex-wrap items-center gap-1.5">
          {files.map((att) => (
            <span
              key={att.id}
              className="inline-flex items-center gap-1.5 rounded border border-border bg-secondary/60 px-2 py-0.5 text-[11px] text-muted-foreground"
            >
              {att.media_type === 'application/pdf' || /\.md$/i.test(att.file_name) ? (
                <FileText className="h-3 w-3 text-sky-400/90" />
              ) : (
                <Paperclip className="h-3 w-3" />
              )}
              <span className="text-foreground/90">{att.file_name}</span>
              <span className="font-mono text-[10px]">
                {Math.max(1, Math.round(att.size_bytes / 1024))}KB
              </span>
            </span>
          ))}
        </div>
      )}

      {lightbox &&
        typeof document !== 'undefined' &&
        createPortal(
          <div
            role="dialog"
            aria-modal="true"
            aria-label={lightbox.att.file_name}
            className="fixed inset-0 z-[100] flex items-center justify-center bg-black/80 backdrop-blur-sm p-6"
            onClick={() => setLightbox(null)}
          >
            <div
              className="relative flex max-h-[90vh] max-w-[90vw] flex-col overflow-hidden rounded-xl border border-border bg-panel shadow-2xl"
              onClick={(e) => e.stopPropagation()}
            >
              <div className="flex shrink-0 items-center justify-between gap-4 border-b border-border/80 px-3.5 py-2 text-xs">
                <div className="flex items-center gap-2 min-w-0">
                  <ImageIcon className="h-3.5 w-3.5 text-violet-400 shrink-0" />
                  <span className="truncate font-medium text-foreground">{lightbox.att.file_name}</span>
                  <span className="font-mono text-[10.5px] text-muted-foreground shrink-0">
                    {Math.max(1, Math.round(lightbox.att.size_bytes / 1024))}KB
                  </span>
                </div>
                <button
                  type="button"
                  onClick={() => setLightbox(null)}
                  aria-label="Close image preview"
                  className="rounded-md p-1 text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
                >
                  <X className="h-4 w-4" />
                </button>
              </div>
              <div className="min-h-0 flex-1 overflow-auto bg-black/50 p-4 flex items-center justify-center">
                <img
                  src={lightbox.src}
                  alt={lightbox.att.file_name}
                  className="block max-h-[78vh] max-w-[84vw] w-auto h-auto object-contain rounded"
                />
              </div>
            </div>
          </div>,
          document.body,
        )}
    </>
  );
}
