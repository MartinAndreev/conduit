import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { openExternalURL } from '@/shared/lib/openExternal';
import { createChatQueries, type InlineVisualDTO } from '../api/queries';
import {
  buildVisualSrcDoc,
  createHeightGovernor,
  generateRandomHex,
  readHostVisualTheme,
  VISUAL_DEFAULT_HEIGHT,
} from '../lib/visualShell';

export interface UseInlineVisualParams {
  visualId: string;
  transport?: DaemonTransport | null;
  initialVisual?: InlineVisualDTO | null;
}

const LINK_OPEN_COOLDOWN_MS = 5000;

export function useInlineVisual({ visualId, transport, initialVisual }: UseInlineVisualParams) {
  const containerRef = useRef<HTMLDivElement>(null);
  const iframeRef = useRef<HTMLIFrameElement>(null);
  const fullscreenIframeRef = useRef<HTMLIFrameElement>(null);

  const [inView, setInView] = useState<boolean>(() => typeof IntersectionObserver === 'undefined');
  const [reloadKey, setReloadKey] = useState(0);
  const [height, setHeight] = useState(VISUAL_DEFAULT_HEIGHT);
  const [copied, setCopied] = useState(false);
  const [fullscreen, setFullscreen] = useState(false);

  const governorRef = useRef(createHeightGovernor());
  const lastLinkOpenRef = useRef(0);

  // Lazy-activate fetch once the card nears the viewport.
  useEffect(() => {
    if (inView || initialVisual) return;
    const node = containerRef.current;
    if (!node || typeof IntersectionObserver === 'undefined') {
      setInView(true);
      return;
    }
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) {
          setInView(true);
          observer.disconnect();
        }
      },
      { rootMargin: '240px 0px' },
    );
    observer.observe(node);
    return () => observer.disconnect();
  }, [inView, initialVisual]);

  const query = useQuery<InlineVisualDTO>({
    queryKey: ['inline-visual', visualId],
    queryFn: async () => {
      if (!transport) {
        throw new Error('Daemon connection unavailable');
      }
      return createChatQueries(transport).getVisual(visualId);
    },
    enabled: !initialVisual && inView && Boolean(transport),
    staleTime: 5 * 60_000,
    retry: 1,
    initialData: initialVisual ?? undefined,
  });

  const visual = initialVisual ?? query.data ?? null;

  // Fresh channel + CSP nonce whenever visual revision or reloadKey changes.
  const { channel, nonce } = useMemo(
    () => ({
      channel: generateRandomHex(16),
      nonce: generateRandomHex(16),
    }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [visual?.revision, reloadKey],
  );

  useEffect(() => {
    governorRef.current = createHeightGovernor();
    setHeight(VISUAL_DEFAULT_HEIGHT);
  }, [visual?.revision, reloadKey]);

  const srcDoc = useMemo(() => {
    if (!visual) return '';
    return buildVisualSrcDoc({
      html: visual.html,
      channel,
      nonce,
      theme: readHostVisualTheme(),
      allowExternalOrigins: !visual.has_local_images,
    });
  }, [visual, channel, nonce]);

  // Forward live host theme/typography changes into active iframes without reload.
  useEffect(() => {
    if (!visual || typeof MutationObserver === 'undefined' || typeof document === 'undefined') return;
    const pushTheme = () => {
      const next = readHostVisualTheme();
      const payload = {
        type: 'conduit-visual-theme',
        channel,
        css: next.css,
        colorScheme: next.colorScheme,
      };
      iframeRef.current?.contentWindow?.postMessage(payload, '*');
      fullscreenIframeRef.current?.contentWindow?.postMessage(payload, '*');
    };
    const observer = new MutationObserver(pushTheme);
    observer.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ['style', 'class', 'data-theme'],
    });
    return () => observer.disconnect();
  }, [visual, channel]);

  // Handle sandboxed iframe height & external-link messages strictly by source + channel.
  useEffect(() => {
    if (!visual || typeof window === 'undefined') return;

    const allowedStaticLinks = new Set(visual.static_links ?? []);

    const handleMessage = (event: MessageEvent) => {
      const isInlineSource = iframeRef.current && event.source === iframeRef.current.contentWindow;
      const isModalSource = fullscreenIframeRef.current && event.source === fullscreenIframeRef.current.contentWindow;
      if (!isInlineSource && !isModalSource) return;

      const data = event.data as Record<string, unknown> | null;
      if (!data || data.channel !== channel) return;

      if (data.type === 'conduit-visual-height' && isInlineSource && typeof data.height === 'number') {
        const nextHeight = governorRef.current.accept(data.height);
        if (nextHeight !== null) {
          setHeight(nextHeight);
        }
        return;
      }

      if (data.type === 'conduit-visual-open-link' && typeof data.href === 'string') {
        const now = Date.now();
        if (now - lastLinkOpenRef.current < LINK_OPEN_COOLDOWN_MS) return;

        // Require transient user activation when supported by the browser engine.
        const activation = (navigator as Navigator & { userActivation?: { isActive: boolean } }).userActivation;
        if (activation && !activation.isActive) return;

        try {
          const parsed = new URL(data.href);
          if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') return;
          if (visual.has_local_images && !allowedStaticLinks.has(parsed.href)) {
            return;
          }
          lastLinkOpenRef.current = now;
          void openExternalURL(parsed.href);
        } catch {
          // ignore malformed href
        }
      }
    };

    window.addEventListener('message', handleMessage);
    return () => window.removeEventListener('message', handleMessage);
  }, [visual, channel]);

  // Close fullscreen modal on Escape.
  useEffect(() => {
    if (!fullscreen) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setFullscreen(false);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [fullscreen]);

  const reload = useCallback(() => {
    setReloadKey((k) => k + 1);
  }, []);

  const copyHtml = useCallback(() => {
    if (!visual?.html) return;
    void navigator.clipboard?.writeText(visual.html).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 1600);
    });
  }, [visual?.html]);

  return {
    containerRef,
    iframeRef,
    fullscreenIframeRef,
    visual,
    isLoading: !initialVisual && (query.isLoading || !inView),
    error: query.error instanceof Error ? query.error.message : null,
    srcDoc,
    reloadKey,
    height,
    copied,
    fullscreen,
    setFullscreen,
    reload,
    copyHtml,
    refetch: query.refetch,
  };
}
