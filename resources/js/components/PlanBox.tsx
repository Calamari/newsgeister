import { Button, DataTable } from '@ds';
import { Link, router } from '@inertiajs/react';
import { useState } from 'react';
import type { ReactNode } from 'react';

import { useFormat } from '../lib/format';
import { useTexts } from '../lib/i18n';
import { useBillingFormat, UpgradeChoice } from './Billing';
import { Lines } from './Layout';
import { NoticeBox } from './Notice';
import type { BillingView, Interval, Receipt, Subscription } from '../types/billing';

const texts = {
    en: {
        onPaid: (plan: ReactNode): ReactNode => ['You are on ', plan, '.'],
        paid: 'Paid',
        free: 'Free',
        setOnServer: 'Your plan was set on the server, without a subscription. There is nothing to pay.',
        finishing: 'Finishing your upgrade…',
        finishingText: 'Mollie tells us about your payment in a moment. This box changes by itself.',
        stillWaiting: 'Still waiting for Mollie',
        stillWaitingText: 'This takes longer than usual. Refresh in a moment, or contact us.',
        nothingCharged: 'Nothing was charged',
        nothingChargedText: 'The payment was cancelled or didn’t go through. You can upgrade again whenever you like.',
        onItsWay: 'Payment on its way',
        onItsWayText: 'Mollie is processing your payment. Paid starts as soon as it has gone through.',
        needed: 'Payment needed',
        changeMethod: 'Change payment method',
        neededText:
            'Your payments didn’t go through, so you are on Free. Change your payment method to pay the open period and Paid comes back at once.',
        onFree: (plan: ReactNode, messages: number): ReactNode => [
            'You are on ',
            plan,
            `: ads later on, your recommendations are always public, Mosaic tiles and ${messages} agent messages a day.`,
        ],
        paidAdds: 'Paid adds:',
        noAds: 'No ads',
        chosenPeople: 'Recommendations only to the people you choose',
        combinedFeed: 'The combined feed of your friends’ recommendations',
        styles: 'Even grid and Compact list besides Mosaic tiles',
        agentMessages: (paid: number, free: number) => `${paid} agent messages a day instead of ${free}`,
        morningPdf: 'The Morning PDF',
        later: '· later',
        ended: 'Your subscription ended',
        endedText: 'Your bank declined the payments, so the subscription ended.',
        keepUntil: (day: ReactNode): ReactNode => [
            'You keep Paid until ',
            day,
            ', the end of the period you paid for. Upgrade again then to continue.',
        ],
        upgradeAgain: 'Upgrade again to continue.',
        failed: 'Payment failed',
        failedText: (day: ReactNode): ReactNode => [
            'Your last payment didn’t go through or was reversed by your bank. You keep Paid until ',
            day,
            '. Change your payment method to pay the open period; otherwise the subscription ends that day.',
        ],
        methodBroken: 'Payment method no longer works',
        methodBrokenText:
            'Your bank revoked the permission to charge this payment method. Change it so the next payment goes through.',
        cancelledText: (day: ReactNode): ReactNode => [
            'Cancelled. You keep Paid until ',
            day,
            ', then you are on Free. Nothing more is charged.',
        ],
        billed: (interval: Interval) => `Billed ${interval}`,
        paidUntil: (day: ReactNode): ReactNode => ['Paid until ', day, '.'],
        nextPayment: (day: string) => `The next payment is on ${day}.`,
        method: (method: string) => `Payment method: ${method}`,
        keep: 'Keep my subscription',
        nothingBefore: (day: string) => `Nothing is charged before ${day}.`,
        switchTo: (interval: Interval, price: string) => `Switch to ${interval} (${price})`,
        cancel: 'Cancel subscription',
        switchNote: 'A switch starts when your paid period ends; nothing is charged before then.',
        receipt: 'Receipt',
        period: 'Period',
        amount: 'Amount',
        paidOn: (day: string) => `paid ${day}`,
        noVat: 'no VAT (§ 19 UStG)',
        vat: (tax: string, rate: string, country: string) => `VAT ${tax} (${rate}, ${country})`,
        chargedBack: 'charged back: this period wasn’t paid',
        refunded: 'refunded',
        receipts: 'Receipts',
        byEmail: 'Each receipt was also sent to you by email.',
    },
    de: {
        onPaid: (plan: ReactNode): ReactNode => ['Du nutzt ', plan, '.'],
        paid: 'Paid',
        free: 'Free',
        setOnServer: 'Dein Tarif wurde auf dem Server gesetzt, ohne Abo. Es gibt nichts zu bezahlen.',
        finishing: 'Dein Upgrade wird abgeschlossen…',
        finishingText: 'Mollie meldet uns deine Zahlung gleich. Dieser Kasten ändert sich von selbst.',
        stillWaiting: 'Wir warten noch auf Mollie',
        stillWaitingText: 'Das dauert länger als sonst. Lade die Seite gleich neu oder schreib uns.',
        nothingCharged: 'Es wurde nichts abgebucht',
        nothingChargedText:
            'Die Zahlung wurde abgebrochen oder ist nicht durchgegangen. Du kannst jederzeit wieder upgraden.',
        onItsWay: 'Zahlung unterwegs',
        onItsWayText: 'Mollie verarbeitet deine Zahlung. Paid beginnt, sobald sie durchgegangen ist.',
        needed: 'Zahlung nötig',
        changeMethod: 'Zahlungsmethode ändern',
        neededText:
            'Deine Zahlungen sind nicht durchgegangen, deshalb nutzt du Free. Ändere deine Zahlungsmethode, um den offenen Zeitraum zu bezahlen, dann ist Paid sofort wieder da.',
        onFree: (plan: ReactNode, messages: number): ReactNode => [
            'Du nutzt ',
            plan,
            `: später mit Werbung, deine Empfehlungen sind immer öffentlich, Mosaik-Kacheln und ${messages} Nachrichten an den Agenten pro Tag.`,
        ],
        paidAdds: 'Paid bietet zusätzlich:',
        noAds: 'Keine Werbung',
        chosenPeople: 'Empfehlungen nur an die Menschen, die du auswählst',
        combinedFeed: 'Der gemeinsame Feed der Empfehlungen deiner Freunde',
        styles: 'Gleichmäßiges Raster und kompakte Liste neben den Mosaik-Kacheln',
        agentMessages: (paid: number, free: number) => `${paid} Nachrichten an den Agenten pro Tag statt ${free}`,
        morningPdf: 'Das Morgen-PDF',
        later: '· später',
        ended: 'Dein Abo ist beendet',
        endedText: 'Deine Bank hat die Zahlungen abgelehnt, deshalb ist das Abo beendet.',
        keepUntil: (day: ReactNode): ReactNode => [
            'Du behältst Paid bis zum ',
            day,
            ', dem Ende des bezahlten Zeitraums. Upgrade dann erneut, um weiterzumachen.',
        ],
        upgradeAgain: 'Upgrade erneut, um weiterzumachen.',
        failed: 'Zahlung fehlgeschlagen',
        failedText: (day: ReactNode): ReactNode => [
            'Deine letzte Zahlung ist nicht durchgegangen oder wurde von deiner Bank zurückgebucht. Du behältst Paid bis zum ',
            day,
            '. Ändere deine Zahlungsmethode, um den offenen Zeitraum zu bezahlen; sonst endet das Abo an diesem Tag.',
        ],
        methodBroken: 'Die Zahlungsmethode funktioniert nicht mehr',
        methodBrokenText:
            'Deine Bank hat die Erlaubnis für Abbuchungen mit dieser Zahlungsmethode widerrufen. Ändere sie, damit die nächste Zahlung durchgeht.',
        cancelledText: (day: ReactNode): ReactNode => [
            'Gekündigt. Du behältst Paid bis zum ',
            day,
            ', danach nutzt du Free. Es wird nichts mehr abgebucht.',
        ],
        billed: (interval: Interval) => (interval === 'yearly' ? 'Jährliche Abrechnung' : 'Monatliche Abrechnung'),
        paidUntil: (day: ReactNode): ReactNode => ['Bezahlt bis zum ', day, '.'],
        nextPayment: (day: string) => `Die nächste Zahlung ist am ${day}.`,
        method: (method: string) => `Zahlungsmethode: ${method}`,
        keep: 'Mein Abo behalten',
        nothingBefore: (day: string) => `Vor dem ${day} wird nichts abgebucht.`,
        switchTo: (interval: Interval, price: string) =>
            `Zu ${interval === 'yearly' ? 'jährlich' : 'monatlich'} wechseln (${price})`,
        cancel: 'Abo kündigen',
        switchNote: 'Ein Wechsel gilt ab dem Ende deines bezahlten Zeitraums; vorher wird nichts abgebucht.',
        receipt: 'Quittung',
        period: 'Zeitraum',
        amount: 'Betrag',
        paidOn: (day: string) => `bezahlt am ${day}`,
        noVat: 'keine USt. (§ 19 UStG)',
        vat: (tax: string, rate: string, country: string) => `USt. ${tax} (${rate}, ${country})`,
        chargedBack: 'zurückgebucht: dieser Zeitraum wurde nicht bezahlt',
        refunded: 'erstattet',
        receipts: 'Quittungen',
        byEmail: 'Jede Quittung haben wir dir auch per E-Mail geschickt.',
    },
};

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
    const t = useTexts(texts);
    const sub = billing.subscription;

    return (
        <>
            {sub && <SubscriptionNotice sub={sub} endedByBank={billing.endedByBank} />}
            <p className="body ng-soft">
                {t.onPaid(
                    <span key="plan" className="body-strong">
                        {t.paid}
                    </span>,
                )}
            </p>
            <PaidFeatures agentCaps={agentCaps} />
            {sub ? (
                <>
                    <SubscriptionLines sub={sub} smallBusiness={billing.smallBusiness} />
                    <PaidActions sub={sub} billing={billing} />
                </>
            ) : (
                <p className="meta ng-muted">{t.setOnServer}</p>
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
    const t = useTexts(texts);
    const sub = billing.subscription;
    const waiting = checkout?.waiting && !checkout.stopped;

    return (
        <>
            {waiting && (
                <NoticeBox status="agent" title={t.finishing}>
                    {t.finishingText}
                </NoticeBox>
            )}
            {checkout?.waiting && checkout.stopped && (
                <NoticeBox status="warn" title={t.stillWaiting}>
                    {t.stillWaitingText}
                </NoticeBox>
            )}
            {checkout?.unpaid && <NoticeBox title={t.nothingCharged}>{t.nothingChargedText}</NoticeBox>}
            {!checkout?.waiting && billing.pending && (
                <NoticeBox status="agent" title={t.onItsWay}>
                    {t.onItsWayText}
                </NoticeBox>
            )}
            {sub?.live && (
                <NoticeBox
                    status="warn"
                    title={t.needed}
                    actions={<ChangePaymentMethod primary label={t.changeMethod} />}
                >
                    {t.neededText}
                </NoticeBox>
            )}
            {!sub?.live && billing.endedByBank && <EndedByBankNotice />}
            <p className="body ng-soft">
                {t.onFree(
                    <span key="plan" className="body-strong">
                        {t.free}
                    </span>,
                    agentCaps.free,
                )}
            </p>
            <p className="body ng-soft">{t.paidAdds}</p>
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
    const t = useTexts(texts);

    return (
        <ul className="app-features body ng-soft">
            <li>{t.noAds}</li>
            <li>{t.chosenPeople}</li>
            <li>{t.combinedFeed}</li>
            <li>{t.styles}</li>
            <li>{t.agentMessages(agentCaps.paid, agentCaps.free)}</li>
            <li>
                {t.morningPdf} <span className="ng-muted">{t.later}</span>
            </li>
        </ul>
    );
}

/** The subscription ended on Mollie's side: the bank declined its payments or revoked the mandate. */
export function EndedByBankNotice({ paidUntil }: { paidUntil?: string | null }) {
    const t = useTexts(texts);
    const { formatDay } = useBillingFormat();

    return (
        <NoticeBox title={t.ended}>
            {t.endedText}{' '}
            {paidUntil ? (
                <>
                    {t.keepUntil(
                        <span key="day" className="body-strong">
                            {formatDay(paidUntil)}
                        </span>,
                    )}
                </>
            ) : (
                t.upgradeAgain
            )}
        </NoticeBox>
    );
}

/** A failed or reversed payment, or a payment method that stopped working, with the fix. */
function SubscriptionNotice({ sub, endedByBank }: { sub: Subscription; endedByBank: boolean }) {
    const t = useTexts(texts);
    const { formatDay } = useBillingFormat();
    if (sub.pastDue) {
        return (
            <NoticeBox status="warn" title={t.failed} actions={<ChangePaymentMethod primary label={t.changeMethod} />}>
                {t.failedText(
                    <span key="day" className="body-strong">
                        {formatDay(sub.graceEnds)}
                    </span>,
                )}
            </NoticeBox>
        );
    }
    if (sub.live && sub.methodInvalid) {
        return (
            <NoticeBox
                status="warn"
                title={t.methodBroken}
                actions={<ChangePaymentMethod primary label={t.changeMethod} />}
            >
                {t.methodBrokenText}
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
    const t = useTexts(texts);
    const { formatDay, priceLine } = useBillingFormat();
    if (sub.cancelled) {
        return (
            <p className="body ng-soft">
                {t.cancelledText(
                    <span key="day" className="body-strong">
                        {formatDay(sub.paidUntil)}
                    </span>,
                )}
            </p>
        );
    }

    return (
        <div className="app-stack app-stack--tight">
            <p className="body ng-soft">
                {t.billed(sub.interval)}
                {sub.amount ? ` (${priceLine(sub.amount, sub.interval, smallBusiness)})` : ''}.{' '}
                {sub.paidUntil && (
                    <>
                        {t.paidUntil(
                            <span key="day" className="body-strong">
                                {formatDay(sub.paidUntil)}
                            </span>,
                        )}{' '}
                    </>
                )}
                {sub.nextPaymentDate && !sub.pastDue && t.nextPayment(formatDay(sub.nextPaymentDate))}
            </p>
            {sub.paymentMethod && <p className="meta ng-muted">{t.method(sub.paymentMethod)}</p>}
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
    const t = useTexts(texts);
    const { formatDay, formatAmount } = useBillingFormat();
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
                    {t.keep}
                </Button>
                <span className="meta ng-muted">{t.nothingBefore(formatDay(sub.paidUntil))}</span>
            </div>
        ) : null;
    }

    return (
        <div className="app-stack app-stack--tight">
            <div className="app-buttons">
                {sub.canChangeMethod && !inNotice && !sub.methodInvalid && (
                    <ChangePaymentMethod label={t.changeMethod} />
                )}
                {sub.canSwitch && otherPrice && (
                    <Button type="button" disabled={busy} onClick={switchInterval}>
                        {t.switchTo(other, formatAmount(otherPrice))}
                    </Button>
                )}
                <Link className="app-link app-underline meta" href="/billing/cancel">
                    {t.cancel}
                </Link>
            </div>
            {sub.canSwitch && otherPrice && <p className="meta ng-muted">{t.switchNote}</p>}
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

/** The receipts we sent by email, newest first. */
function Receipts({ receipts }: { receipts: Receipt[] }) {
    const t = useTexts(texts);
    const format = useFormat();
    // "11 Jan 2027": short, for the receipts table.
    const shortDay = (iso: string) =>
        format.date(iso, {
            day: 'numeric',
            month: 'short',
            year: 'numeric',
            timeZone: 'UTC',
        });
    const receiptColumns = [
        { key: 'receipt', label: t.receipt },
        { key: 'period', label: t.period },
        { key: 'amount', label: t.amount, align: 'right' as const },
    ];
    const rows = receipts.map((r) => ({
        receipt: (
            <Lines>
                <span className="body-strong">{r.number}</span>
                <span className="meta ng-muted">{t.paidOn(shortDay(r.paidAt))}</span>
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
                <span className="meta ng-muted">{r.smallBusiness ? t.noVat : t.vat(r.tax, r.rate, r.country)}</span>
                {r.chargedBack && <span className="meta ng-muted">{t.chargedBack}</span>}
                {!r.chargedBack && r.refunded && <span className="meta ng-muted">{t.refunded}</span>}
            </Lines>
        ),
    }));

    return (
        <div className="app-stack app-stack--tight">
            <p className="body-strong">{t.receipts}</p>
            <DataTable columns={receiptColumns} rows={rows} minWidth={0} />
            <p className="meta ng-muted">{t.byEmail}</p>
        </div>
    );
}
