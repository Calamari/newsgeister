import { router } from '@inertiajs/react';
import { useEffect, useState } from 'react';

/**
 * Whether the app can reach the server: false while the browser is offline,
 * or after a visit failed for lack of a connection, until the next visit
 * gets through or the browser is back online.
 */
export function useConnected(): boolean {
    const [connected, setConnected] = useState(true);

    useEffect(() => {
        setConnected(navigator.onLine);
        const online = () => setConnected(true);
        const offline = () => setConnected(false);
        window.addEventListener('online', online);
        window.addEventListener('offline', offline);
        const stopError = router.on('networkError', (event) => {
            if (isConnectionError(event.detail.error)) {
                offline();
            }
        });
        // Any answer from the server means the connection works again.
        const stops = (['success', 'error', 'httpException'] as const).map((name) => router.on(name, online));

        return () => {
            window.removeEventListener('online', online);
            window.removeEventListener('offline', offline);
            stopError();
            stops.forEach((stop) => stop());
        };
    }, []);

    return connected;
}

/**
 * Whether a failed visit failed for lack of a connection (Inertia's
 * HttpNetworkError), not because of an error in the page or its handlers,
 * which Inertia reports through the same event.
 */
export function isConnectionError(error: unknown): boolean {
    return (error as { code?: unknown } | null)?.code === 'ERR_NETWORK';
}

let toldLang = '';

/**
 * Registers the service worker (served by the app at /sw.js, ADR 0014),
 * which shows the Offline page when a page can't be loaded, and tells it the
 * page's language, which that page is then shown in. Only in a build: on the
 * dev server the assets come from Vite and change all the time.
 */
export function startServiceWorker(lang: string): void {
    if (!import.meta.env.PROD || !('serviceWorker' in navigator)) {
        return;
    }
    void navigator.serviceWorker.register('/sw.js').catch(() => undefined);
    tellServiceWorker(lang);
    // A new worker (after a deploy) is told again.
    navigator.serviceWorker.addEventListener('controllerchange', () => {
        const last = toldLang;
        toldLang = '';
        tellServiceWorker(last);
    });
}

export function tellServiceWorker(lang: string): void {
    if (!import.meta.env.PROD || !('serviceWorker' in navigator) || lang === toldLang) {
        return;
    }
    toldLang = lang;
    void navigator.serviceWorker.ready.then((registration) => registration.active?.postMessage({ lang }));
}
