import { Button, Card, PageHeader } from '@ds';
import { Link, router } from '@inertiajs/react';
import { useState } from 'react';

import { formatDay } from '../../components/Billing';
import { CardHeading } from '../../components/Layout';
import { UserShell } from '../../components/UserShell';
import type { Subscription } from '../../types/billing';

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
    const [busy, setBusy] = useState(false);
    const until = formatDay(subscription.paidUntil);

    function cancel() {
        setBusy(true);
        router.post('/billing/cancel', {}, { onFinish: () => setBusy(false) });
    }

    return (
        <UserShell title="Cancel your subscription" area="settings">
            <PageHeader title="Cancel your subscription" subtitle="Ends at the end of the period you paid for" />
            <Card>
                <div className="app-stack">
                    {subscription.cancelled ? (
                        <>
                            <CardHeading>Already cancelled</CardHeading>
                            <p className="body ng-soft">
                                Your subscription ends on <span className="body-strong">{until}</span>. You keep Paid
                                until then; nothing more is charged.
                            </p>
                            <div className="app-buttons">
                                <Button href="/settings#plan">Back to Settings</Button>
                            </div>
                        </>
                    ) : (
                        <>
                            <CardHeading>What happens</CardHeading>
                            <ul className="app-features body ng-soft">
                                {subscription.paidAhead ? (
                                    <li>
                                        You keep Paid until{' '}
                                        <span className="body-strong">{until || 'the end of the period'}</span>, and
                                        nothing more is charged.
                                    </li>
                                ) : (
                                    <li>
                                        A payment is still open, so the period you paid for has ended: nothing more is
                                        charged, and you are on Free once the subscription has ended.
                                    </li>
                                )}
                                <li>
                                    {subscription.paidAhead ? 'Then you' : 'You'} are on Free: new recommendations are
                                    public, the friends feed shows its preview and the stream goes back to Mosaic tiles.
                                    Your recommendations so far keep who they were sent to, and your settings stay for
                                    when you come back.
                                </li>
                                {subscription.paidAhead && (
                                    <li>Until that day you can take the cancellation back in Settings.</li>
                                )}
                            </ul>
                            <div className="app-buttons">
                                <Button type="button" variant="primary" disabled={busy} onClick={cancel}>
                                    Cancel my subscription
                                </Button>
                                <Link className="app-link app-underline" href="/settings#plan">
                                    Keep my subscription
                                </Link>
                            </div>
                        </>
                    )}
                </div>
            </Card>
        </UserShell>
    );
}
