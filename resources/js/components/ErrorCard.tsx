import { Button, Card } from '@ds';

import { useTexts } from '../lib/i18n';

interface ErrorText {
    title: string;
    text: string;
}

const texts: Record<'en' | 'de', { home: string; back: string; errors: Record<number, ErrorText>; other: ErrorText }> =
    {
        en: {
            home: 'Go to the start page',
            back: 'Go back',
            errors: {
                403: { title: 'Not allowed', text: 'You can’t open this page.' },
                404: { title: 'Page not found', text: 'This page doesn’t exist, or it was removed.' },
                419: {
                    title: 'Page expired',
                    text: 'The page was open too long. Reload it and try again; nothing was sent.',
                },
                429: { title: 'Too many requests', text: 'You did that a lot just now. Wait a minute and try again.' },
                500: {
                    title: 'Something went wrong',
                    text: 'This is our fault, and we’ve been told. Try again in a moment.',
                },
                503: {
                    title: 'Down for maintenance',
                    text: 'NewsGeister is being updated. Try again in a few minutes.',
                },
            },
            other: { title: 'Something went wrong', text: 'Try again in a moment.' },
        },
        de: {
            home: 'Zur Startseite',
            back: 'Zurück',
            errors: {
                403: { title: 'Nicht erlaubt', text: 'Diese Seite kannst du nicht öffnen.' },
                404: { title: 'Seite nicht gefunden', text: 'Diese Seite gibt es nicht, oder sie wurde entfernt.' },
                419: {
                    title: 'Seite abgelaufen',
                    text: 'Die Seite war zu lange offen. Lade sie neu und versuch es noch einmal; nichts wurde gesendet.',
                },
                429: {
                    title: 'Zu viele Anfragen',
                    text: 'Das war gerade sehr oft. Warte eine Minute und versuch es noch einmal.',
                },
                500: {
                    title: 'Etwas ist schiefgegangen',
                    text: 'Das liegt an uns, und wir wissen Bescheid. Versuch es gleich noch einmal.',
                },
                503: {
                    title: 'Wartungsarbeiten',
                    text: 'NewsGeister wird gerade aktualisiert. Versuch es in ein paar Minuten noch einmal.',
                },
            },
            other: { title: 'Etwas ist schiefgegangen', text: 'Versuch es gleich noch einmal.' },
        },
    };

/** The title and text for an HTTP status, in the guest pages' language. */
export function useErrorText(status: number): ErrorText & { home: string; back: string } {
    const t = useTexts(texts);
    return { ...(t.errors[status] ?? t.other), home: t.home, back: t.back };
}

/**
 * The card of the error pages (403, 404, 419, 429, 500, 503 and any other
 * status). The status stays visible as a caption; the server's message is
 * not shown, it can be technical.
 */
export function ErrorCard({ status }: { status: number }) {
    const text = useErrorText(status);

    return (
        <Card>
            <div className="app-stack">
                <p className="caption ng-muted">{status}</p>
                <h1 className="title-page app-cardhead">{text.title}</h1>
                <p className="body ng-soft">{text.text}</p>
                <div className="app-buttons">
                    <Button variant="primary" href="/">
                        {text.home}
                    </Button>
                    <Button onClick={() => window.history.back()}>{text.back}</Button>
                </div>
            </div>
        </Card>
    );
}
