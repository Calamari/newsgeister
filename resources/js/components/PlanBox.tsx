import { Button, StatusBadge } from '@ds';
import { Link, router } from '@inertiajs/react';
import { useState } from 'react';

import { formatDay, priceLine, UpgradeChoice } from './Billing';
import type { BillingView } from '../types/billing';

export interface PlanBoxProps {
    plan: 'free' | 'paid';
    billing: BillingView;
    /** Agent messages a day on each plan. */
    agentCaps: { free: number; paid: number };
    /** Back from Stripe Checkout and the plan isn't paid yet: waiting for Stripe's message. */
    finishing?: boolean;
    /** Waited long enough and Stripe's message hasn't come. */
    slow?: boolean;
    /** Back from Stripe Checkout without paying. */
    cancelled?: boolean;
}

/**
 * The plan part of Settings: what the plan includes, the price as Stripe has
 * it, the subscription's status and period, and Upgrade, Manage billing or
 * Cancel. The plan itself only changes when Stripe says so.
 */
export function PlanBox({ plan, billing, agentCaps, finishing, slow, cancelled }: PlanBoxProps) {
    const sub = billing.subscription;

    if (plan === 'paid') {
        return (
            <div className="app-stack">
                {sub?.pastDue && (
                    <StatusBadge status="warn">
                        Your last payment didn’t go through. Stripe tries again over the next days; update your payment
                        method under Manage billing to keep Paid.
                    </StatusBadge>
                )}
                <p className="body ng-soft">
                    You are on <span className="body-strong">Paid</span>.
                </p>
                <PaidFeatures agentCaps={agentCaps} />
                {sub && <SubscriptionLines billing={billing} />}
                {!sub && (
                    <p className="meta ng-muted">
                        Your plan was set on the server, without a subscription. There is nothing to pay.
                    </p>
                )}
                {sub && <PaidActions billing={billing} />}
            </div>
        );
    }

    return (
        <div className="app-stack">
            {finishing && (
                <div role="status" className="app-stack app-stack--tight">
                    <StatusBadge status="agent">Finishing your upgrade…</StatusBadge>
                    <p className="meta ng-muted">
                        {slow
                            ? 'Stripe hasn’t told us about your payment yet. This box changes as soon as it does; you can leave this page meanwhile.'
                            : 'Stripe tells us about your payment in a moment. This box changes by itself.'}
                    </p>
                </div>
            )}
            {cancelled && !finishing && (
                <p className="meta ng-muted" role="status">
                    You left the checkout before paying, so nothing was charged. You can upgrade whenever you like.
                </p>
            )}
            {sub?.unpaid && (
                <StatusBadge status="warn">
                    Your payments didn’t go through, so you are on Free. Update your payment method under Manage billing
                    and Paid comes back with the next payment.
                </StatusBadge>
            )}
            {sub?.incomplete && (
                <StatusBadge status="warn">
                    Your first payment hasn’t gone through yet. Finish it under Manage billing.
                </StatusBadge>
            )}
            <p className="body ng-soft">
                You are on <span className="body-strong">Free</span>: ads later on, your recommendations are always
                public, Mosaic tiles and {agentCaps.free} agent messages a day.
            </p>
            <p className="body ng-soft">Paid adds:</p>
            <PaidFeatures agentCaps={agentCaps} />
            {sub ? (
                <PaidActions billing={billing} />
            ) : (
                !finishing && (
                    <>
                        <UpgradeChoice enabled={billing.enabled} prices={billing.prices} />
                        {billing.canManage && (
                            <div>
                                <ManageBilling label="Invoices" />
                            </div>
                        )}
                    </>
                )
            )}
        </div>
    );
}

function PaidFeatures({ agentCaps }: { agentCaps: { free: number; paid: number } }) {
    return (
        <ul className="app-features body ng-soft">
            <li>No ads</li>
            <li>Recommendations only to the people you choose</li>
            <li>The combined feed of your friends’ recommendations</li>
            <li>Even grid and Compact list besides Mosaic tiles</li>
            <li>
                {agentCaps.paid} agent messages a day instead of {agentCaps.free}
            </li>
            <li>
                The Morning PDF <span className="ng-muted">· later</span>
            </li>
        </ul>
    );
}

/** Status, interval and the end of the period, with the notices that go with them. */
function SubscriptionLines({ billing }: { billing: BillingView }) {
    const sub = billing.subscription!;
    const price = sub.interval === 'year' ? billing.prices.yearly : billing.prices.monthly;
    const billed = sub.interval === 'year' ? 'yearly' : 'monthly';

    return (
        <div className="app-stack app-stack--tight">
            {sub.cancelling ? (
                <p className="body ng-soft">
                    Cancelled. You keep Paid until <span className="body-strong">{formatDay(sub.endsAt)}</span>, then
                    you are on Free. Nothing more is charged.
                </p>
            ) : (
                <p className="body ng-soft">
                    Billed {billed}
                    {price ? ` (${priceLine(price)})` : ''}.{' '}
                    {sub.periodEnd && (
                        <>
                            The next period starts on <span className="body-strong">{formatDay(sub.periodEnd)}</span>.
                        </>
                    )}
                </p>
            )}
            <p className="meta ng-muted">Status at Stripe: {sub.status.replace('_', ' ')}</p>
        </div>
    );
}

function PaidActions({ billing }: { billing: BillingView }) {
    const sub = billing.subscription;
    const [busy, setBusy] = useState(false);

    function keep() {
        setBusy(true);
        router.delete('/billing/cancel', { preserveScroll: true, onFinish: () => setBusy(false) });
    }

    return (
        <div className="app-buttons">
            {billing.canManage && <ManageBilling label="Manage billing" />}
            {sub && !sub.unpaid && !sub.incomplete && sub.cancelling && (
                <Button type="button" disabled={busy} onClick={keep}>
                    Keep my subscription
                </Button>
            )}
            {sub && !sub.unpaid && !sub.incomplete && !sub.cancelling && (
                <Link className="app-link app-underline meta" href="/billing/cancel">
                    Cancel subscription
                </Link>
            )}
        </div>
    );
}

/** Opens the Stripe customer portal: payment method, invoices, switching between monthly and yearly. */
function ManageBilling({ label }: { label: string }) {
    const [busy, setBusy] = useState(false);

    function open() {
        setBusy(true);
        router.post('/billing/portal', {}, { preserveScroll: true, onFinish: () => setBusy(false) });
    }

    return (
        <Button type="button" disabled={busy} onClick={open}>
            {label}
        </Button>
    );
}
