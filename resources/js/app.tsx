import '../css/app.css';
import { createInertiaApp, router } from '@inertiajs/react';

import { pageLang } from './lib/i18n';

void createInertiaApp({
    serverHead: true,
    progress: {
        color: 'var(--accent)',
    },
});

// The server sets <html lang> on a full page load; a visit keeps it right.
router.on('navigate', (event) => {
    const { page } = event.detail;
    document.documentElement.lang = pageLang(page.component, page.props.locale);
});
