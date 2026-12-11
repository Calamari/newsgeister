import { Button, Card, Chip, DataTable, PageHeader, SegmentedControl, StatTile, TextField } from '@ds';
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
    refundFailed: boolean;
    createdAt: string;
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
    /** Paid this calendar year in cents, in all and to other EU countries (after refunds and chargebacks). */
    year: { year: number; all: number; abroad: number; smallBusiness: boolean };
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
 * the server), not here.
 */
export default function Index({ people, after, next, handle, paid, billing, counts, year }: Props) {
    const query = (change: Record<string, string | number | boolean>) => {
        const params: Record<string, string | number> = {};
        const merged = { handle, paid, after: 0, ...change };
        if (merged.handle) params.handle = merged.handle as string;
        if (merged.paid) params.paid = 1;
        if (Number(merged.after) > 0) params.after = Number(merged.after);
        router.get('/admin/people', params, { preserveScroll: true });
    };

    const rows = people.map((p) => ({
        person: (
            <Lines>
                <span>@{p.handle}</span>
                <span className="meta ng-muted">since {formatDay(p.createdAt)}</span>
            </Lines>
        ),
        plan: (
            <Lines>
                <span>{p.plan === 'paid' ? <Chip tone="accent">Paid</Chip> : <Chip>Free</Chip>}</span>
                {p.planOverride && (
                    <span className="meta ng-muted">
                        set on the server{p.planOverrideUntil ? ` until ${formatDay(p.planOverrideUntil)}` : ''}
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
                    {p.refundFailed ? ' · a refund failed, check Mollie' : ''}
                </span>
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
                <StatTile label={`Paid in ${year.year}`} value={euros(year.all)} note="after refunds and chargebacks" />
                <StatTile
                    label={`To other EU countries in ${year.year}`}
                    value={euros(year.abroad)}
                    note={
                        year.smallBusiness
                            ? 'of the €10,000 EU threshold (small business rule)'
                            : 'VAT of their country charged'
                    }
                />
            </Row>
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
