import { useCallback, useEffect, useRef } from 'react';

import { send } from './http';

/** How long a tile must be on screen to count as seen. */
const SEEN_AFTER_MS = 1000;
/** How often the seen tiles go to the server. */
const FLUSH_EVERY_MS = 5000;
const MAX_BATCH = 100;

/**
 * Records impressions: a tile (an element with data-story) that is at least
 * half on screen for a second counts once per page, and the counted ones go
 * to /events in batches, also when the page is hidden or left.
 */
export function useImpressions(): (element: HTMLElement | null) => void | (() => void) {
    const observer = useRef<IntersectionObserver | null>(null);
    const timers = useRef(new Map<number, number>());
    const seen = useRef(new Set<number>());
    const queue = useRef<number[]>([]);
    const elements = useRef(new Set<HTMLElement>());

    const flush = useCallback(() => {
        while (queue.current.length > 0) {
            const impressions = queue.current.splice(0, MAX_BATCH);
            send('POST', '/events', { impressions }).catch(() => {});
        }
    }, []);

    useEffect(() => {
        observer.current = new IntersectionObserver(
            (entries) => {
                for (const entry of entries) {
                    const id = Number((entry.target as HTMLElement).dataset.story);
                    if (!id || seen.current.has(id)) {
                        continue;
                    }
                    if (entry.isIntersecting) {
                        if (!timers.current.has(id)) {
                            timers.current.set(
                                id,
                                window.setTimeout(() => {
                                    timers.current.delete(id);
                                    seen.current.add(id);
                                    queue.current.push(id);
                                }, SEEN_AFTER_MS),
                            );
                        }
                    } else {
                        window.clearTimeout(timers.current.get(id));
                        timers.current.delete(id);
                    }
                }
            },
            { threshold: 0.5 },
        );
        elements.current.forEach((element) => observer.current?.observe(element));
        const interval = window.setInterval(flush, FLUSH_EVERY_MS);
        const onHide = () => {
            if (document.visibilityState === 'hidden') {
                flush();
            }
        };
        document.addEventListener('visibilitychange', onHide);
        window.addEventListener('pagehide', flush);
        const pending = timers.current;

        return () => {
            observer.current?.disconnect();
            observer.current = null;
            window.clearInterval(interval);
            document.removeEventListener('visibilitychange', onHide);
            window.removeEventListener('pagehide', flush);
            pending.forEach((timer) => window.clearTimeout(timer));
            flush();
        };
    }, [flush]);

    // The cleanup stops watching a tile that goes away or stops being shown
    // as seeable (the cards below the top of the phone stack), so a hidden
    // tile isn't counted.
    return useCallback((element: HTMLElement | null) => {
        if (!element || elements.current.has(element)) {
            return;
        }
        elements.current.add(element);
        observer.current?.observe(element);

        return () => {
            elements.current.delete(element);
            observer.current?.unobserve(element);
            const id = Number(element.dataset.story);
            window.clearTimeout(timers.current.get(id));
            timers.current.delete(id);
        };
    }, []);
}
