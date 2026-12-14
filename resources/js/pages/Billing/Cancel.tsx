import { Button, Card, PageHeader } from '@ds';
import { Link, router } from '@inertiajs/react';
import { useState } from 'react';

import { useBillingFormat } from '../../components/Billing';
import { CardHeading } from '../../components/Layout';
import { UserShell } from '../../components/UserShell';
import { useTexts } from '../../lib/i18n';
import type { Subscription } from '../../types/billing';

const texts = {
    en: {
        title: 'Cancel your subscription',
        subtitle: 'Ends at the end of the period you paid for',
        already: 'Already cancelled',
        endsOn: 'Your subscription ends on',
        endsAfter: '. You keep Paid until then; nothing more is charged.',
        back: 'Back to Settings',
        what: 'What happens',
        keepUntil: 'You keep Paid until',
        endOfPeriod: 'the end of the period',
        keepAfter: ', and nothing more is charged.',
        open: 'A payment is still open, so the period you paid for has ended: nothing more is charged, and you are on Free once the subscription has ended.',
        free: (then: boolean) =>
            `${then ? 'Then you' : 'You'} are on Free: new recommendations are public, the friends feed shows its preview and the stream goes back to Mosaic tiles. Your recommendations so far keep who they were sent to, and your settings stay for when you come back.`,
        takeBack: 'Until that day you can take the cancellation back in Settings.',
        cancel: 'Cancel my subscription',
        keep: 'Keep my subscription',
    },
    de: {
        title: 'Dein Abo kündigen',
        subtitle: 'Endet mit dem Ende des bezahlten Zeitraums',
        already: 'Schon gekündigt',
        endsOn: 'Dein Abo endet am',
        endsAfter: '. Bis dahin behältst du Paid; es wird nichts mehr abgebucht.',
        back: 'Zurück zu den Einstellungen',
        what: 'Was passiert',
        keepUntil: 'Du behältst Paid bis zum',
        endOfPeriod: 'Ende des Zeitraums',
        keepAfter: ', und es wird nichts mehr abgebucht.',
        open: 'Eine Zahlung ist noch offen, deshalb ist der bezahlte Zeitraum vorbei: Es wird nichts mehr abgebucht, und du nutzt Free, sobald das Abo beendet ist.',
        free: (then: boolean) =>
            `${then ? 'Danach nutzt du' : 'Du nutzt'} Free: Neue Empfehlungen sind öffentlich, der Freunde-Feed zeigt seine Vorschau, und der Stream zeigt wieder Mosaik-Kacheln. Deine bisherigen Empfehlungen behalten ihre Empfänger, und deine Einstellungen bleiben für den Fall, dass du zurückkommst.`,
        takeBack: 'Bis zu diesem Tag kannst du die Kündigung in den Einstellungen zurücknehmen.',
        cancel: 'Mein Abo kündigen',
        keep: 'Mein Abo behalten',
    },
};

interface Props {
    subscription: Subscription;
}

/**
 * Cancelling on our own site, with one button: the subscription is cancelled
 * at Mollie at once, so nothing more is charged, and Paid stays until the end
 * of the period paid for. A cancellation can be taken back from Settings
 * until that day.
 */
export default function Cancel({ subscription }: Props) {
    const t = useTexts(texts);
    const { formatDay } = useBillingFormat();
    const [busy, setBusy] = useState(false);
    const until = formatDay(subscription.paidUntil);

    function cancel() {
        setBusy(true);
        router.post('/billing/cancel', {}, { onFinish: () => setBusy(false) });
    }

    return (
        <UserShell title={t.title} area="settings">
            <PageHeader title={t.title} subtitle={t.subtitle} />
            <Card>
                <div className="app-stack">
                    {subscription.cancelled ? (
                        <>
                            <CardHeading>{t.already}</CardHeading>
                            <p className="body ng-soft">
                                {t.endsOn} <span className="body-strong">{until}</span>
                                {t.endsAfter}
                            </p>
                            <div className="app-buttons">
                                <Button href="/settings#plan">{t.back}</Button>
                            </div>
                        </>
                    ) : (
                        <>
                            <CardHeading>{t.what}</CardHeading>
                            <ul className="app-features body ng-soft">
                                {subscription.paidAhead ? (
                                    <li>
                                        {t.keepUntil} <span className="body-strong">{until || t.endOfPeriod}</span>
                                        {t.keepAfter}
                                    </li>
                                ) : (
                                    <li>{t.open}</li>
                                )}
                                <li>{t.free(subscription.paidAhead)}</li>
                                {subscription.paidAhead && <li>{t.takeBack}</li>}
                            </ul>
                            <div className="app-buttons">
                                <Button type="button" variant="primary" disabled={busy} onClick={cancel}>
                                    {t.cancel}
                                </Button>
                                <Link className="app-link app-underline" href="/settings#plan">
                                    {t.keep}
                                </Link>
                            </div>
                        </>
                    )}
                </div>
            </Card>
        </UserShell>
    );
}
