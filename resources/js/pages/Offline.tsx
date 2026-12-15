import { useEffect } from 'react';

import { OfflineState, useOfflineTitle } from '../components/ErrorState';
import { GuestShell } from '../components/GuestShell';

/**
 * Shown by the service worker in place of a page that couldn't be loaded
 * (resources/serviceworker/sw.js); the address stays the one asked for, so
 * reloading loads that page.
 */
export default function Offline() {
    const title = useOfflineTitle();

    // Tries the page again while the browser says it's online, and once
    // it comes back online: first after a moment, then less and less often.
    // The 'online' event can come before the network works again.
    useEffect(() => {
        let timer: number | undefined;
        let wait = 2000;
        const retry = async () => {
            window.clearTimeout(timer);
            try {
                await fetch(window.location.href, { method: 'HEAD', cache: 'no-store' });
                window.location.reload();
            } catch {
                timer = window.setTimeout(() => void retry(), wait);
                wait = Math.min(wait * 2, 60_000);
            }
        };
        const online = () => {
            wait = 2000;
            void retry();
        };
        if (navigator.onLine) {
            timer = window.setTimeout(() => void retry(), wait);
        }
        window.addEventListener('online', online);

        return () => {
            window.clearTimeout(timer);
            window.removeEventListener('online', online);
        };
    }, []);

    return (
        <GuestShell title={title} offline>
            <OfflineState />
        </GuestShell>
    );
}
