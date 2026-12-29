import { useEffect, useRef, useState } from 'react';

/** True while the element is on the screen or a bit away from it. Heavy content is mounted only then. */
export function useNearViewport<T extends HTMLElement>(margin = 600) {
  const ref = useRef<T>(null);
  const [near, setNear] = useState(() => typeof IntersectionObserver === 'undefined');
  useEffect(() => {
    if (!ref.current || typeof IntersectionObserver === 'undefined') return;
    const observer = new IntersectionObserver((entries) => setNear(entries[entries.length - 1].isIntersecting), {
      rootMargin: `${margin}px 0px`,
    });
    observer.observe(ref.current);
    return () => observer.disconnect();
  }, [margin]);
  return { ref, near };
}
