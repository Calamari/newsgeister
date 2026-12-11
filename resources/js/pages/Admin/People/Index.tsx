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
    customerId: string;
    subscriptionStatus: string;
    interval: string;
    periodEnd: string | null;
    cancelling: boolean;
    createdAt: string;
    /** The customer in the Stripe dashboard; empty without one. */
    dashboardUrl: string;
}

interface Props {
    people: Person[];
    page: number;
    more: boolean;
    handle: string;
    paid: boolean;
    /** Stripe is set up. */
    billing: boolean;
    counts: { paid: number; all: number };
}

const columns = [
    { key: 'person', label: 'Person' },
    { key: 'plan', label: 'Plan' },
    { key: 'subscription', label: 'Subscription' },
    { key: 'period', label: 'Period ends' },
    { key: 'stripe', label: 'Stripe' },
];

/**
 * Who is on which plan: the plan the app uses, the newest Stripe
 * subscription behind it and a link to the customer in the Stripe
 * dashboard. Plans change in Stripe (or with `users:plan` on the server),
 * not here.
 */
export default function Index({ people, page, more, handle, paid, billing, counts }: Props) {
    const query = (next: Record<string, string | number | boolean>) => {
        const params: Record<string, string | number> = {};
        const merged = { handle, paid, page: 1, ...next };
        if (merged.handle) params.handle = merged.handle as string;
        if (merged.paid) params.paid = 1;
        if (Number(merged.page) > 1) params.page = Number(merged.page);
        router.get('/admin/people', params, { preserveScroll: true });
    };

    const rows = people.map((p) => ({
        person: (
            <Lines>
                <span>@{p.handle}</span>
                <span className="meta ng-muted">since {formatDay(p.createdAt)}</span>
            </Lines>
        ),
        plan: p.plan === 'paid' ? <Chip tone="accent">Paid</Chip> : <Chip>Free</Chip>,
        subscription: p.subscriptionStatus ? (
            <Lines>
                <span>{p.subscriptionStatus.replace('_', ' ')}</span>
                <span className="meta ng-muted">
                    {p.interval === 'year' ? 'yearly' : 'monthly'}
                    {p.cancelling ? ' · cancelled, runs to the end' : ''}
                </span>
            </Lines>
        ) : (
            <span className="ng-muted">{p.plan === 'paid' ? 'none (set on the server)' : 'none'}</span>
        ),
        period: p.periodEnd ? formatDay(p.periodEnd) : '–',
        stripe: p.dashboardUrl ? (
            <TextLink href={p.dashboardUrl} external>
                {p.customerId}
            </TextLink>
        ) : (
            '–'
        ),
    }));

    return (
        <AdminShell title="People">
            <PageHeader title="People" subtitle="Plans and Stripe subscriptions" />
            {!billing && (
                <Notice status="warn">
                    Stripe is not set up, so nobody can subscribe. Plans set with users:plan still work.
                </Notice>
            )}
            <Row>
                <StatTile label="Paid" value={counts.paid.toLocaleString('en')} note="people on the paid plan" />
                <StatTile label="People" value={counts.all.toLocaleString('en')} note="all accounts" />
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
            {(page > 1 || more) && (
                <div className="app-buttons">
                    {page > 1 && <Button onClick={() => query({ page: page - 1 })}>Newer</Button>}
                    {more && <Button onClick={() => query({ page: page + 1 })}>Older</Button>}
                </div>
            )}
        </AdminShell>
    );
}
