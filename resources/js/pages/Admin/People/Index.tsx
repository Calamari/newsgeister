import { Button, Card, Chip, DataTable, PageHeader, SegmentedControl, StatTile, StatusBadge, TextField } from '@ds';
import { Form, router } from '@inertiajs/react';

import { AdminShell } from '../../../components/AdminShell';
import { formatDay } from '../../../components/Billing';
import { Lines, Row } from '../../../components/Layout';
import { Notice } from '../../../components/Notice';
import { TextLink } from '../../../components/TextLink';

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

const euros = (cents: number) =>
    new Intl.NumberFormat('en-GB', { style: 'currency', currency: 'EUR' }).format(cents / 100);

const columns = [
    { key: 'person', label: 'Person' },
    { key: 'plan', label: 'Plan' },
    { key: 'subscription', label: 'Subscription' },
    { key: 'period', label: 'Paid until' },
    { key: 'mollie', label: 'Mollie' },
];

/**
 * Who is on which plan: the plan the app uses, the Mollie subscription
 * behind it, the end of the period paid for and a link to the customer in
 * the Mollie dashboard. Plans change through Mollie (or with `users:plan` on
 * the server), not here. A person whose address hard-bounced can have the
 * bounce cleared here, once they say it works again.
 */
export default function Index({ people, after, next, handle, paid, billing, counts, years, failedRefunds }: Props) {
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
                <span className="meta ng-muted">since {formatDay(p.createdAt)}</span>
                {p.bounces && (
                    <span className="app-buttons">
                        <StatusBadge status="warn">Address bounces</StatusBadge>
                        <Button size="sm" onClick={() => clearBounce(p)}>
                            Clear bounce
                        </Button>
                    </span>
                )}
            </Lines>
        ),
        plan: (
            <Lines>
                <span>{p.plan === 'paid' ? <Chip tone="accent">Paid</Chip> : <Chip>Free</Chip>}</span>
                {p.planOverride && (
                    <span className="meta ng-muted">
                        set on the server
                        {p.planOverrideUntil ? ` until ${formatDay(p.planOverrideUntil)}` : ''}
                    </span>
                )}
            </Lines>
        ),
        subscription: p.subscriptionStatus ? (
            <Lines>
                <span>{p.subscriptionStatus}</span>
                <span className="meta ng-muted">
                    {p.interval === 'year' ? 'yearly' : 'monthly'}
                    {p.pastDueSince ? ` · payment failed ${formatDay(p.pastDueSince)}` : ''}
                    {p.duplicates > 0 ? ` · ${p.duplicates} duplicate${p.duplicates > 1 ? 's' : ''} refunded` : ''}
                    {p.refundFailed ? ' · a refund failed, tried again' : ''}
                </span>
                {p.chargedBack && (
                    <span className="meta ng-muted">
                        charged back: {formatDay(p.chargedBack.start)} – {formatDay(p.chargedBack.end)}
                    </span>
                )}
            </Lines>
        ) : (
            <span className="ng-muted">{p.plan === 'paid' ? 'none (set on the server)' : 'none'}</span>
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
        <AdminShell title="People">
            <PageHeader title="People" subtitle="Plans and Mollie subscriptions" />
            {!billing && (
                <Notice status="warn">
                    Mollie is not set up, so nobody can subscribe. Plans set with users:plan still work.
                </Notice>
            )}
            <Row>
                <StatTile label="Paid" value={counts.paid.toLocaleString('en')} note="people on the paid plan" />
                <StatTile label="People" value={counts.all.toLocaleString('en')} note="all accounts" />
            </Row>
            {years.years.map((y) => (
                <Row key={y.year}>
                    <StatTile
                        label={`Paid in ${y.year}`}
                        value={euros(y.all.cents)}
                        note="from the receipts, after refunds"
                    />
                    <StatTile
                        label={`To other EU countries in ${y.year}`}
                        value={euros(y.abroad.cents)}
                        note={
                            years.smallBusiness
                                ? 'of the €10,000 EU threshold (small business rule)'
                                : 'VAT of their country charged'
                        }
                    />
                    <StatTile
                        label={`Country unknown in ${y.year}`}
                        value={euros(y.unknown.cents)}
                        note={`so at most ${euros(y.atMost.cents)} to other EU countries`}
                    />
                </Row>
            ))}
            {failedRefunds.length > 0 && (
                <Notice status="warn">
                    {failedRefunds.length} refund{failedRefunds.length > 1 ? 's' : ''} didn’t go through and{' '}
                    {failedRefunds.length > 1 ? 'are' : 'is'} tried again by the hourly check:{' '}
                    {failedRefunds.map((f, i) => (
                        <span key={f.paymentId}>
                            {i > 0 && ', '}
                            {f.dashboardUrl ? (
                                <TextLink href={f.dashboardUrl} external>
                                    {f.paymentId}
                                </TextLink>
                            ) : (
                                f.paymentId
                            )}{' '}
                            ({f.closed ? 'closed account' : f.kind}, since {formatDay(f.since)})
                        </span>
                    ))}
                    .
                </Notice>
            )}
            <Card>
                <div className="app-stack">
                    <SegmentedControl
                        label="Plan"
                        options={[
                            { value: 'all', label: 'Everyone' },
                            { value: 'paid', label: 'Paid only' },
                        ]}
                        value={paid ? 'paid' : 'all'}
                        onChange={(value) => query({ paid: value === 'paid' })}
                    />
                    <Form action="/admin/people" method="get">
                        {paid && <input type="hidden" name="paid" value="1" />}
                        <div className="app-searchrow">
                            <TextField
                                name="handle"
                                label="Handle starts with"
                                hideLabel
                                placeholder="Handle starts with…"
                                defaultValue={handle}
                            />
                            <Button type="submit" icon="search">
                                Search
                            </Button>
                        </div>
                    </Form>
                </div>
            </Card>
            <Card padding="none">
                {people.length > 0 ? (
                    <DataTable columns={columns} rows={rows} minWidth={760} />
                ) : (
                    <p className="app-empty body">Nobody here.</p>
                )}
            </Card>
            {(after > 0 || next > 0) && (
                <div className="app-buttons">
                    {after > 0 && <Button onClick={() => query({ after: 0 })}>Newest</Button>}
                    {next > 0 && <Button onClick={() => query({ after: next })}>Older</Button>}
                </div>
            )}
        </AdminShell>
    );
}
