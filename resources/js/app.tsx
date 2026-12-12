import '../css/app.css';
import { createInertiaApp, router } from '@inertiajs/react';

import { startErrorTracking } from './lib/errorTracking';
import { pageLang } from './lib/i18n';
import type { SharedProps } from './types/app';

void createInertiaApp({
    serverHead: true,
    progress: {
        color: 'var(--accent)',
    },
});

// The server sets <html lang> on a full page load; a visit keeps it right.
router.on('navigate', (event) => {
    const { page } = event.detail;
    // Browser errors go to a Sentry-compatible service only when the
    // server sets SENTRY_BROWSER_DSN (docs/how-to/monitoring.md).
    if (event.detail.type === 'initial') {
        void startErrorTracking((page.props as SharedProps).errorTracking);
    }
    document.documentElement.lang = pageLang(page.component, page.props.locale);
});
