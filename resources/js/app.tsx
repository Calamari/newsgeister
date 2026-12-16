import '../css/app.css';
import { createInertiaApp, router } from '@inertiajs/react';

import { isConnectionError, startServiceWorker, tellServiceWorker } from './lib/connection';
import { startErrorTracking } from './lib/errorTracking';
import { pageLang } from './lib/i18n';
import { skipLandingPage, watchInstall } from './lib/installedApp';
import type { SharedProps } from './types/app';

void createInertiaApp({
    serverHead: true,
    progress: {
        color: 'var(--accent)',
    },
});

let started = false;

// The server sets <html lang> on a full page load; a visit keeps it right.
router.on('navigate', (event) => {
    const { page } = event.detail;
    // Browser errors go to a Sentry-compatible service only when the
    // server sets SENTRY_BROWSER_DSN (docs/how-to/monitoring.md). The first
    // page is 'initial', or 'history' when back/forward loads it afresh.
    if (!started) {
        started = true;
        void startErrorTracking((page.props as SharedProps).errorTracking);
        startServiceWorker(page.props.locale === 'de' ? 'de' : 'en');
        watchInstall();
    } else {
        tellServiceWorker(page.props.locale === 'de' ? 'de' : 'en');
    }
    document.documentElement.lang = pageLang(page.component, page.props.locale);
    skipLandingPage(page.component, page.flash);
});

// A visit that fails for lack of a connection shows a notice in the page
// (ConnectionNotice) instead of an unhandled error. Other errors that come
// through this event (a page that fails to render) still reach error
// tracking. (Preventing it also skips Inertia's onPrefetchError, which would
// leave a failed prefetch pending; the app doesn't prefetch.)
router.on('networkError', (event) => {
    if (isConnectionError(event.detail.error)) {
        event.preventDefault();
    }
});
