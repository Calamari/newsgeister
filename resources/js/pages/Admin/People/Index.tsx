import { Button, Card, Chip, DataTable, PageHeader, SegmentedControl, StatTile, StatusBadge, TextField } from '@ds';
import { Form, router } from '@inertiajs/react';

import { AdminShell } from '../../../components/AdminShell';
import { useBillingFormat } from '../../../components/Billing';
import { Lines, Row } from '../../../components/Layout';
import { Notice } from '../../../components/Notice';
import { TextLink } from '../../../components/TextLink';
import { useFormat } from '../../../lib/format';
import { useTexts } from '../../../lib/i18n';

const texts = {
    en: {
        person: 'Person',
        plan: 'Plan',
        subscription: 'Subscription',
        paidUntil: 'Paid until',
        mollie: 'Mollie',
        since: (day: string) => `since ${day}`,
        bounces: 'Address bounces',
        clearBounce: 'Clear bounce',
        paid: 'Paid',
        free: 'Free',
        setOnServer: 'set on the server',
        until: (day: string) => ` until ${day}`,
        yearly: 'yearly',
        monthly: 'monthly',
        paymentFailed: (day: string) => ` · payment failed ${day}`,
        duplicates: (n: number) => ` · ${n} duplicate${n > 1 ? 's' : ''} refunded`,
        refundFailed: ' · a refund failed, tried again',
        chargedBack: (from: string, to: string) => `charged back: ${from} – ${to}`,
        noneServer: 'none (set on the server)',
        none: 'none',
        title: 'People',
        subtitle: 'Plans and Mollie subscriptions',
        noMollie: 'Mollie is not set up, so nobody can subscribe. Plans set with users:plan still work.',
        paidNote: 'people on the paid plan',
        allNote: 'all accounts',
        paidIn: (year: number) => `Paid in ${year}`,
        fromReceipts: 'from the receipts, after refunds',
        abroad: (year: number) => `To other EU countries in ${year}`,
        threshold: 'of the €10,000 EU threshold (small business rule)',
        vatCharged: 'VAT of their country charged',
        unknown: (year: number) => `Country unknown in ${year}`,
        atMost: (amount: string) => `so at most ${amount} to other EU countries`,
        refunds: (n: number) =>
            `${n} refund${n > 1 ? 's' : ''} didn’t go through and ${n > 1 ? 'are' : 'is'} tried again by the hourly check: `,
        refund: (closed: boolean, kind: string, since: string) =>
            ` (${closed ? 'closed account' : kind}, since ${since})`,
        everyone: 'Everyone',
        paidOnly: 'Paid only',
        handle: 'Handle starts with',
        handlePlaceholder: 'Handle starts with…',
        search: 'Search',
        nobody: 'Nobody here.',
        newest: 'Newest',
        older: 'Older',
    },
    de: {
        person: 'Person',
        plan: 'Tarif',
        subscription: 'Abo',
        paidUntil: 'Bezahlt bis',
        mollie: 'Mollie',
        since: (day: string) => `seit ${day}`,
        bounces: 'Adresse unzustellbar',
        clearBounce: 'Unzustellbarkeit aufheben',
        paid: 'Paid',
        free: 'Free',
        setOnServer: 'auf dem Server gesetzt',
        until: (day: string) => ` bis ${day}`,
        yearly: 'jährlich',
        monthly: 'monatlich',
        paymentFailed: (day: string) => ` · Zahlung fehlgeschlagen am ${day}`,
        duplicates: (n: number) => ` · ${n} ${n > 1 ? 'Doppelzahlungen' : 'Doppelzahlung'} erstattet`,
        refundFailed: ' · eine Erstattung ist fehlgeschlagen, wird erneut versucht',
        chargedBack: (from: string, to: string) => `zurückgebucht: ${from} – ${to}`,
        noneServer: 'keins (auf dem Server gesetzt)',
        none: 'keins',
        title: 'Personen',
        subtitle: 'Tarife und Mollie-Abos',
        noMollie:
            'Mollie ist nicht eingerichtet, deshalb kann niemand ein Abo abschließen. Mit users:plan gesetzte Tarife funktionieren weiter.',
        paidNote: 'Menschen im bezahlten Tarif',
        allNote: 'alle Konten',
        paidIn: (year: number) => `Bezahlt ${year}`,
        fromReceipts: 'laut Quittungen, nach Erstattungen',
        abroad: (year: number) => `In andere EU-Länder ${year}`,
        threshold: 'der EU-Schwelle von 10.000 € (Kleinunternehmerregelung)',
        vatCharged: 'USt. ihres Landes berechnet',
        unknown: (year: number) => `Land unbekannt ${year}`,
        atMost: (amount: string) => `also höchstens ${amount} in andere EU-Länder`,
        refunds: (n: number) =>
            `${n} ${n > 1 ? 'Erstattungen sind' : 'Erstattung ist'} nicht durchgegangen und ${n > 1 ? 'werden' : 'wird'} von der stündlichen Prüfung erneut versucht: `,
        refund: (closed: boolean, kind: string, since: string) =>
            ` (${closed ? 'geschlossenes Konto' : kind}, seit ${since})`,
        everyone: 'Alle',
        paidOnly: 'Nur Paid',
        handle: 'Handle beginnt mit',
        handlePlaceholder: 'Handle beginnt mit…',
        search: 'Suchen',
        nobody: 'Hier ist niemand.',
        newest: 'Neueste',
        older: 'Ältere',
    },
};

interface Person {
    id: number;
    handle: string;
    plan: 'free' | 'paid';
    /** The plan was set with users:plan; it wins over Mollie until planOverrideUntil (null: no end). */
    planOverride: boolean;
    planOverrideUntil: string | null;
    customerId: string;
    /** The customer in the Mollie dashboard; empty without one. */
    dashboardUrl: string;
    subscriptionStatus: string;
    interval: string;
    /** The end of the period paid for. */
    paidUntil: string | null;
    /** A payment failed or was charged back on this day. */
    pastDueSince: string | null;
    /** Duplicate payments or subscriptions the app refunded or ended. */
    duplicates: number;
    /** A refund Mollie refused; the app tries it again. */
    refundFailed: boolean;
    /** The latest period whose payment the bank took back (also an older one). */
    chargedBack: { start: string; end: string; at: string | null } | null;
    /** A provider reported the address as a hard bounce: only sign-in emails and alerts reach it. */
    bounces: boolean;
    createdAt: string;
}

/** What people paid in one calendar year in Berlin, from the receipts, after refunds and chargebacks. */
interface Year {
    year: number;
    all: Money;
    /** To other EU countries, by the country evidence. */
    abroad: Money;
    /** Without evidence of a country (the receipt fell back to Germany). */
    unknown: Money;
    /** abroad and unknown together: the figure to watch against the threshold. */
    atMost: Money;
}

interface Money {
    cents: number;
    currency: string;
}

/** A refund Mollie refused, also of a closed account; the app tries it again. */
interface FailedRefund {
    customerId: string;
    dashboardUrl: string;
    kind: string;
    paymentId: string;
    closed: boolean;
    error: string;
    since: string;
}

interface Props {
    people: Person[];
    /** The id this page starts after; 0 for the newest. */
    after: number;
    /** The id the next (older) page starts after; 0 when there is none. */
    next: number;
    handle: string;
    paid: boolean;
    /** Mollie is set up. */
    billing: boolean;
    counts: { paid: number; all: number };
    /** This calendar year and the last. */
    years: { years: Year[]; smallBusiness: boolean };
    failedRefunds: FailedRefund[];
}

/**
 * Who is on which plan: the plan the app uses, the Mollie subscription
 * behind it, the end of the period paid for and a link to the customer in
 * the Mollie dashboard. Plans change through Mollie (or with `users:plan` on
 * the server), not here. A person whose address hard-bounced can have the
 * bounce cleared here, once they say it works again.
 */
export default function Index({ people, after, next, handle, paid, billing, counts, years, failedRefunds }: Props) {
    const t = useTexts(texts);
    const format = useFormat();
    const { euros } = format;
    const { formatDay } = useBillingFormat();
    const columns = [
        { key: 'person', label: t.person },
        { key: 'plan', label: t.plan },
        { key: 'subscription', label: t.subscription },
        { key: 'period', label: t.paidUntil },
        { key: 'mollie', label: t.mollie },
    ];
    const query = (change: Record<string, string | number | boolean>) => {
        const params: Record<string, string | number> = {};
        const merged = { handle, paid, after: 0, ...change };
        if (merged.handle) params.handle = merged.handle as string;
        if (merged.paid) params.paid = 1;
        if (Number(merged.after) > 0) params.after = Number(merged.after);
        router.get('/admin/people', params, { preserveScroll: true });
    };

    const clearBounce = (p: Person) =>
        router.delete(`/admin/people/${p.id}/bounce`, {
            preserveScroll: true,
            preserveState: true,
        });

    const rows = people.map((p) => ({
        person: (
            <Lines>
                <span>@{p.handle}</span>
                <span className="meta ng-muted">{t.since(formatDay(p.createdAt))}</span>
                {p.bounces && (
                    <span className="app-buttons">
                        <StatusBadge status="warn">{t.bounces}</StatusBadge>
                        <Button size="sm" onClick={() => clearBounce(p)}>
                            {t.clearBounce}
                        </Button>
                    </span>
                )}
            </Lines>
        ),
        plan: (
            <Lines>
                <span>{p.plan === 'paid' ? <Chip tone="accent">{t.paid}</Chip> : <Chip>{t.free}</Chip>}</span>
                {p.planOverride && (
                    <span className="meta ng-muted">
                        {t.setOnServer}
                        {p.planOverrideUntil ? t.until(formatDay(p.planOverrideUntil)) : ''}
                    </span>
                )}
            </Lines>
        ),
        subscription: p.subscriptionStatus ? (
            <Lines>
                <span>{p.subscriptionStatus}</span>
                <span className="meta ng-muted">
                    {p.interval === 'year' ? t.yearly : t.monthly}
                    {p.pastDueSince ? t.paymentFailed(formatDay(p.pastDueSince)) : ''}
                    {p.duplicates > 0 ? t.duplicates(p.duplicates) : ''}
                    {p.refundFailed ? t.refundFailed : ''}
                </span>
                {p.chargedBack && (
                    <span className="meta ng-muted">
                        {t.chargedBack(formatDay(p.chargedBack.start), formatDay(p.chargedBack.end))}
                    </span>
                )}
            </Lines>
        ) : (
            <span className="ng-muted">{p.plan === 'paid' ? t.noneServer : t.none}</span>
        ),
        period: p.paidUntil ? formatDay(p.paidUntil) : '–',
        mollie: p.dashboardUrl ? (
            <TextLink href={p.dashboardUrl} external>
                {p.customerId}
            </TextLink>
        ) : (
            p.customerId || '–'
        ),
    }));

    return (
        <AdminShell title={t.title}>
            <PageHeader title={t.title} subtitle={t.subtitle} />
            {!billing && <Notice status="warn">{t.noMollie}</Notice>}
            <Row>
                <StatTile label={t.paid} value={format.number(counts.paid)} note={t.paidNote} />
                <StatTile label={t.title} value={format.number(counts.all)} note={t.allNote} />
            </Row>
            {years.years.map((y) => (
                <Row key={y.year}>
                    <StatTile label={t.paidIn(y.year)} value={euros(y.all.cents)} note={t.fromReceipts} />
                    <StatTile
                        label={t.abroad(y.year)}
                        value={euros(y.abroad.cents)}
                        note={years.smallBusiness ? t.threshold : t.vatCharged}
                    />
                    <StatTile
                        label={t.unknown(y.year)}
                        value={euros(y.unknown.cents)}
                        note={t.atMost(euros(y.atMost.cents))}
                    />
                </Row>
            ))}
            {failedRefunds.length > 0 && (
                <Notice status="warn">
                    {t.refunds(failedRefunds.length)}
                    {failedRefunds.map((f, i) => (
                        <span key={f.paymentId}>
                            {i > 0 && ', '}
                            {f.dashboardUrl ? (
                                <TextLink href={f.dashboardUrl} external>
                                    {f.paymentId}
                                </TextLink>
                            ) : (
                                f.paymentId
                            )}
                            {t.refund(f.closed, f.kind, formatDay(f.since))}
                        </span>
                    ))}
                    .
                </Notice>
            )}
            <Card>
                <div className="app-stack">
                    <SegmentedControl
                        label={t.plan}
                        options={[
                            { value: 'all', label: t.everyone },
                            { value: 'paid', label: t.paidOnly },
                        ]}
                        value={paid ? 'paid' : 'all'}
                        onChange={(value) => query({ paid: value === 'paid' })}
                    />
                    <Form action="/admin/people" method="get">
                        {paid && <input type="hidden" name="paid" value="1" />}
                        <div className="app-searchrow">
                            <TextField
                                name="handle"
                                label={t.handle}
                                hideLabel
                                placeholder={t.handlePlaceholder}
                                defaultValue={handle}
                            />
                            <Button type="submit" icon="search">
                                {t.search}
                            </Button>
                        </div>
                    </Form>
                </div>
            </Card>
            <Card padding="none">
                {people.length > 0 ? (
                    <DataTable columns={columns} rows={rows} minWidth={760} />
                ) : (
                    <p className="app-empty body">{t.nobody}</p>
                )}
            </Card>
            {(after > 0 || next > 0) && (
                <div className="app-buttons">
                    {after > 0 && <Button onClick={() => query({ after: 0 })}>{t.newest}</Button>}
                    {next > 0 && <Button onClick={() => query({ after: next })}>{t.older}</Button>}
                </div>
            )}
        </AdminShell>
    );
}
