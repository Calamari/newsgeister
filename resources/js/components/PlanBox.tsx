import { Button, DataTable } from '@ds';
import { Link, router } from '@inertiajs/react';
import { useState } from 'react';

import { formatAmount, formatDay, priceLine, UpgradeChoice } from './Billing';
import { Lines } from './Layout';
import { NoticeBox } from './Notice';
import type { BillingView, Interval, Receipt, Subscription } from '../types/billing';

/** Where the person is after coming back from Mollie's checkout (Settings?payment=return). */
export interface CheckoutReturn {
    /** Waiting for the payment: Settings reloads the box every two seconds. */
    waiting: boolean;
    /** Waited two minutes without news; Settings stopped asking. */
    stopped: boolean;
    /** The checkout ended without paying (cancelled, failed or expired). */
    unpaid: boolean;
}

export interface PlanBoxProps {
    plan: 'free' | 'paid';
    billing: BillingView;
    /** Agent messages a day on each plan. */
    agentCaps: { free: number; paid: number };
    checkout?: CheckoutReturn;
}

/** Statuses of a checkout that ended without a payment. */
export const UNPAID_CHECKOUT = ['canceled', 'expired', 'failed'];

/**
 * The plan part of Settings: what the plan includes, the price, the
 * subscription's status, the period paid for and the payment method, the
 * actions (Change payment method, Switch to yearly or monthly, Cancel or
 * Keep) and the receipts. The plan itself only changes once Mollie confirms
 * a payment.
 */
export function PlanBox({ plan, billing, agentCaps, checkout }: PlanBoxProps) {
    const sub = billing.subscription;

    return (
        <div className="app-stack">
            {plan === 'paid' ? (
                <PaidPlan billing={billing} agentCaps={agentCaps} />
            ) : (
                <FreePlan billing={billing} agentCaps={agentCaps} checkout={checkout} />
            )}
            {sub && plan === 'free' && sub.live && <PaidActions sub={sub} billing={billing} inNotice />}
            {billing.receipts.length > 0 && <Receipts receipts={billing.receipts} />}
        </div>
    );
}

function PaidPlan({ billing, agentCaps }: { billing: BillingView; agentCaps: PlanBoxProps['agentCaps'] }) {
    const sub = billing.subscription;

    return (
        <>
            {sub && <SubscriptionNotice sub={sub} endedByBank={billing.endedByBank} />}
            <p className="body ng-soft">
                You are on <span className="body-strong">Paid</span>.
            </p>
            <PaidFeatures agentCaps={agentCaps} />
            {sub ? (
                <>
                    <SubscriptionLines sub={sub} smallBusiness={billing.smallBusiness} />
                    <PaidActions sub={sub} billing={billing} />
                </>
            ) : (
                <p className="meta ng-muted">
                    Your plan was set on the server, without a subscription. There is nothing to pay.
                </p>
            )}
        </>
    );
}

function FreePlan({
    billing,
    agentCaps,
    checkout,
}: {
    billing: BillingView;
    agentCaps: PlanBoxProps['agentCaps'];
    checkout?: CheckoutReturn;
}) {
    const sub = billing.subscription;
    const waiting = checkout?.waiting && !checkout.stopped;

    return (
        <>
            {waiting && (
                <NoticeBox status="agent" title="Finishing your upgrade…">
                    Mollie tells us about your payment in a moment. This box changes by itself.
                </NoticeBox>
            )}
            {checkout?.waiting && checkout.stopped && (
                <NoticeBox status="warn" title="Still waiting for Mollie">
                    This takes longer than usual. Refresh in a moment, or contact us.
                </NoticeBox>
            )}
            {checkout?.unpaid && (
                <NoticeBox title="Nothing was charged">
                    The payment was cancelled or didn’t go through. You can upgrade again whenever you like.
                </NoticeBox>
            )}
            {!checkout?.waiting && billing.pending && (
                <NoticeBox status="agent" title="Payment on its way">
                    Mollie is processing your payment. Paid starts as soon as it has gone through.
                </NoticeBox>
            )}
            {sub?.live && (
                <NoticeBox
                    status="warn"
                    title="Payment needed"
                    actions={<ChangePaymentMethod primary label="Change payment method" />}
                >
                    Your payments didn’t go through, so you are on Free. Change your payment method to pay the open
                    period and Paid comes back at once.
                </NoticeBox>
            )}
            {!sub?.live && billing.endedByBank && <EndedByBankNotice />}
            <p className="body ng-soft">
                You are on <span className="body-strong">Free</span>: ads later on, your recommendations are always
                public, Mosaic tiles and {agentCaps.free} agent messages a day.
            </p>
            <p className="body ng-soft">Paid adds:</p>
            <PaidFeatures agentCaps={agentCaps} />
            {billing.canUpgrade && !checkout?.waiting && (
                <UpgradeChoice
                    enabled={billing.enabled}
                    prices={billing.prices}
                    smallBusiness={billing.smallBusiness}
                />
            )}
        </>
    );
}

function PaidFeatures({ agentCaps }: { agentCaps: PlanBoxProps['agentCaps'] }) {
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

/** The subscription ended on Mollie's side: the bank declined its payments or revoked the mandate. */
export function EndedByBankNotice({ paidUntil }: { paidUntil?: string | null }) {
    return (
        <NoticeBox title="Your subscription ended">
            Your bank declined the payments, so the subscription ended.{' '}
            {paidUntil ? (
                <>
                    You keep Paid until <span className="body-strong">{formatDay(paidUntil)}</span>, the end of the
                    period you paid for. Upgrade again then to continue.
                </>
            ) : (
                'Upgrade again to continue.'
            )}
        </NoticeBox>
    );
}

/** A failed or reversed payment, or a payment method that stopped working, with the fix. */
function SubscriptionNotice({ sub, endedByBank }: { sub: Subscription; endedByBank: boolean }) {
    if (sub.pastDue) {
        return (
            <NoticeBox
                status="warn"
                title="Payment failed"
                actions={<ChangePaymentMethod primary label="Change payment method" />}
            >
                Your last payment didn’t go through or was reversed by your bank. You keep Paid until{' '}
                <span className="body-strong">{formatDay(sub.graceEnds)}</span>. Change your payment method to pay the
                open period; otherwise the subscription ends that day.
            </NoticeBox>
        );
    }
    if (sub.live && sub.methodInvalid) {
        return (
            <NoticeBox
                status="warn"
                title="Payment method no longer works"
                actions={<ChangePaymentMethod primary label="Change payment method" />}
            >
                Your bank revoked the permission to charge this payment method. Change it so the next payment goes
                through.
            </NoticeBox>
        );
    }
    if (!sub.live && endedByBank) {
        return <EndedByBankNotice paidUntil={sub.paidAhead ? sub.paidUntil : null} />;
    }

    return null;
}

/** Price, interval, the period paid for, the next payment and the payment method. */
function SubscriptionLines({ sub, smallBusiness }: { sub: Subscription; smallBusiness: boolean }) {
    if (sub.cancelled) {
        return (
            <p className="body ng-soft">
                Cancelled. You keep Paid until <span className="body-strong">{formatDay(sub.paidUntil)}</span>, then you
                are on Free. Nothing more is charged.
            </p>
        );
    }

    return (
        <div className="app-stack app-stack--tight">
            <p className="body ng-soft">
                Billed {sub.interval}
                {sub.amount ? ` (${priceLine(sub.amount, sub.interval, smallBusiness)})` : ''}.{' '}
                {sub.paidUntil && (
                    <>
                        Paid until <span className="body-strong">{formatDay(sub.paidUntil)}</span>.{' '}
                    </>
                )}
                {sub.nextPaymentDate && !sub.pastDue && <>The next payment is on {formatDay(sub.nextPaymentDate)}.</>}
            </p>
            {sub.paymentMethod && <p className="meta ng-muted">Payment method: {sub.paymentMethod}</p>}
        </div>
    );
}

/**
 * Change payment method, Switch, Cancel; Keep for a cancelled subscription.
 * inNotice: the "Payment needed" notice already offers Change payment method.
 */
function PaidActions({
    sub,
    billing,
    inNotice = false,
}: {
    sub: Subscription;
    billing: BillingView;
    inNotice?: boolean;
}) {
    const [busy, setBusy] = useState(false);
    const other: Interval = sub.interval === 'yearly' ? 'monthly' : 'yearly';
    const otherPrice = other === 'yearly' ? billing.prices.yearly : billing.prices.monthly;

    function keep() {
        setBusy(true);
        router.delete('/billing/cancel', {
            preserveScroll: true,
            onFinish: () => setBusy(false),
        });
    }

    function switchInterval() {
        setBusy(true);
        router.put('/billing/interval', { interval: other }, { preserveScroll: true, onFinish: () => setBusy(false) });
    }

    if (sub.cancelled) {
        return sub.canKeep ? (
            <div className="app-buttons">
                <Button type="button" disabled={busy} onClick={keep}>
                    Keep my subscription
                </Button>
                <span className="meta ng-muted">Nothing is charged before {formatDay(sub.paidUntil)}.</span>
            </div>
        ) : null;
    }

    return (
        <div className="app-stack app-stack--tight">
            <div className="app-buttons">
                {sub.canChangeMethod && !inNotice && !sub.methodInvalid && (
                    <ChangePaymentMethod label="Change payment method" />
                )}
                {sub.canSwitch && otherPrice && (
                    <Button type="button" disabled={busy} onClick={switchInterval}>
                        Switch to {other} ({formatAmount(otherPrice)})
                    </Button>
                )}
                <Link className="app-link app-underline meta" href="/billing/cancel">
                    Cancel subscription
                </Link>
            </div>
            {sub.canSwitch && otherPrice && (
                <p className="meta ng-muted">
                    A switch starts when your paid period ends; nothing is charged before then.
                </p>
            )}
        </div>
    );
}

/**
 * Sends the person to Mollie's checkout for a new payment method: a card or PayPal, nothing charged; or, while a
 * payment is owed, that payment, with any method.
 */
function ChangePaymentMethod({ label, primary = false }: { label: string; primary?: boolean }) {
    const [busy, setBusy] = useState(false);

    function open() {
        setBusy(true);
        router.post('/billing/payment-method', {}, { preserveScroll: true, onFinish: () => setBusy(false) });
    }

    return (
        <Button type="button" variant={primary ? 'primary' : 'secondary'} disabled={busy} onClick={open}>
            {label}
        </Button>
    );
}

const receiptColumns = [
    { key: 'receipt', label: 'Receipt' },
    { key: 'period', label: 'Period' },
    { key: 'amount', label: 'Amount', align: 'right' as const },
];

/** "11 Jan 2027": short, for the receipts table. */
function shortDay(iso: string): string {
    return new Date(iso).toLocaleDateString('en-GB', {
        day: 'numeric',
        month: 'short',
        year: 'numeric',
        timeZone: 'UTC',
    });
}

/** The receipts we sent by email, newest first. */
function Receipts({ receipts }: { receipts: Receipt[] }) {
    const rows = receipts.map((r) => ({
        receipt: (
            <Lines>
                <span className="body-strong">{r.number}</span>
                <span className="meta ng-muted">paid {shortDay(r.paidAt)}</span>
            </Lines>
        ),
        period: (
            <Lines>
                <span>{shortDay(r.periodStart)} –</span>
                <span>{shortDay(r.periodEnd)}</span>
            </Lines>
        ),
        amount: (
            <Lines>
                <span>{r.amount}</span>
                <span className="meta ng-muted">
                    {r.smallBusiness ? 'no VAT (§ 19 UStG)' : `VAT ${r.tax} (${r.rate}, ${r.country})`}
                </span>
                {r.chargedBack && <span className="meta ng-muted">charged back: this period wasn’t paid</span>}
                {!r.chargedBack && r.refunded && <span className="meta ng-muted">refunded</span>}
            </Lines>
        ),
    }));

    return (
        <div className="app-stack app-stack--tight">
            <p className="body-strong">Receipts</p>
            <DataTable columns={receiptColumns} rows={rows} minWidth={0} />
            <p className="meta ng-muted">Each receipt was also sent to you by email.</p>
        </div>
    );
}
