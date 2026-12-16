import { useEffect } from 'react';

import { OfflineState, useOfflineTitle } from '../components/ErrorState';
import { GuestShell } from '../components/GuestShell';

const FIRST_WAIT = 2000;
const MAX_WAIT = 60_000;
const WAIT_KEY = 'newsgeister.offline-wait';

/** The wait the last reload left, if it was within the longest wait. */
function lastWait(): number {
    try {
        const [wait, at] = (sessionStorage.getItem(WAIT_KEY) ?? '').split(' ').map(Number);
        return wait > 0 && Date.now() - at < MAX_WAIT * 2 ? wait : FIRST_WAIT;
    } catch {
        return FIRST_WAIT;
    }
}

function rememberWait(wait: number): void {
    try {
        sessionStorage.setItem(WAIT_KEY, `${wait} ${Date.now()}`);
    } catch {
        // Storage may be off; the page then starts with the first wait.
    }
}

/**
 * Shown by the service worker in place of a page that couldn't be loaded
 * (resources/serviceworker/sw.js); the address stays the one asked for, so
 * reloading loads that page.
 */
export default function Offline() {
    const title = useOfflineTitle();

    // Tries the page again while the browser says it's online, and once
    // it comes back online: first after a moment, then less and less often.
    // The 'online' event can come before the network works again. The wait
    // outlives a reload, so a server that answers HEAD but not the page
    // isn't asked every two seconds.
    useEffect(() => {
        let timer: number | undefined;
        let wait = lastWait();
        const retry = async () => {
            window.clearTimeout(timer);
            try {
                await fetch(window.location.href, { method: 'HEAD', cache: 'no-store' });
                rememberWait(Math.min(wait * 2, MAX_WAIT));
                window.location.reload();
            } catch {
                timer = window.setTimeout(() => void retry(), wait);
                wait = Math.min(wait * 2, MAX_WAIT);
            }
        };
        const online = () => {
            wait = FIRST_WAIT;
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
