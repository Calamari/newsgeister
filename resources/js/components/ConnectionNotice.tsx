import { useConnected } from '../lib/connection';
import { useTexts } from '../lib/i18n';
import { Notice } from './Notice';

const texts = {
    en: { offline: 'No connection right now. Pages load again once you’re back online.' },
    de: { offline: 'Gerade keine Verbindung. Seiten laden wieder, sobald du online bist.' },
};

/**
 * A warning above the page while the app can't reach the server: the
 * browser is offline, or a visit failed for lack of a connection. It goes
 * away by itself once a visit gets through or the browser is back online.
 */
export function ConnectionNotice({ connected }: { connected?: boolean }) {
    const live = useConnected();
    const t = useTexts(texts);

    return (connected ?? live) ? null : <Notice status="warn">{t.offline}</Notice>;
}
