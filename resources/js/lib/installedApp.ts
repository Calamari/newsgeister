import { router } from '@inertiajs/react';

/** Whether the page runs as the installed app rather than in a browser tab. */
function installed(): boolean {
    return (
        window.matchMedia('(display-mode: standalone)').matches ||
        (navigator as Navigator & { standalone?: boolean }).standalone === true
    );
}

let component = '';

/**
 * The installed app has no landing page: it opens on the stream (the
 * manifest's start_url), which sends a signed-out person to sign in. Right
 * after installing, though, browsers move the page that was open into the
 * app's window, often the landing page; it then goes on to the stream, as
 * it does when the app shows it later (after signing out).
 */
export function skipLandingPage(pageComponent: string): void {
    component = pageComponent;
    if (component === 'Welcome' && installed()) {
        router.visit('/stream', { replace: true });
    }
}

/** Notices the page that is open becoming the installed app. */
export function watchInstall(): void {
    window.matchMedia('(display-mode: standalone)').addEventListener('change', () => skipLandingPage(component));
}
