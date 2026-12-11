import { Button, Card, DataTable, PageHeader, StatTile } from '@ds';
import { Form } from '@inertiajs/react';

import { AdminShell } from '../../../components/AdminShell';
import { FactList } from '../../../components/FactList';
import { CardHeading, Lines, Row } from '../../../components/Layout';
import { Notice } from '../../../components/Notice';
import { HealthStatus, ItemStatus } from '../../../components/SourceStatus';
import { TextLink } from '../../../components/TextLink';
import { duration, fromNow } from '../../../lib/format';
import type { ItemSummary, SourceSummary } from '../../../types/admin';

interface Props {
    source: SourceSummary;
    items: ItemSummary[];
    windowDays: number;
    now: string;
}

const columns = [
    { key: 'item', label: 'Item', width: 50 },
    { key: 'state', label: 'State' },
    { key: 'published', label: 'Published' },
    { key: 'discovered', label: 'Discovered' },
    { key: 'minutes', label: 'Reading time', align: 'right' as const },
];

export default function Show({ source, items, windowDays, now }: Props) {
    const name = source.title || source.url;

    const rows = items.map((item) => ({
        item: (
            <Lines>
                <TextLink href={item.url} external>
                    {item.title || item.url}
                </TextLink>
                <span className="meta ng-muted">
                    {[
                        `#${item.id}`,
                        item.duplicateOf !== null && `duplicate of #${item.duplicateOf}`,
                        item.tdmReserved && 'TDM reserved: title and link only',
                        item.error,
                    ]
                        .filter(Boolean)
                        .join(' · ')}
                </span>
            </Lines>
        ),
        state: <ItemStatus value={item.state} />,
        published: fromNow(item.publishedAt, now),
        discovered: fromNow(item.createdAt, now),
        minutes: item.readingMinutes ? `${item.readingMinutes} min` : '–',
    }));

    return (
        <AdminShell title={name}>
            <PageHeader
                title={name}
                subtitle={<TextLink href="/admin/sources">All sources</TextLink>}
                actions={
                    <Form action={`/admin/sources/${source.id}/fetches`} method="post">
                        {({ processing }) => (
                            <Button type="submit" variant="primary" disabled={processing || source.health === 'paused'}>
                                Fetch now
                            </Button>
                        )}
                    </Form>
                }
            />

            {source.lastError && <Notice status="warn">Last error: {source.lastError}</Notice>}
            {source.tdmReservedAt && (
                <Notice status="warn">
                    This source reserves text and data mining (found {fromNow(source.tdmReservedAt, now)};{' '}
                    {source.itemsReserved} items in the last {windowDays} days). NewsGeister keeps the title, the link
                    and an excerpt of the feed entry of its reserved items, stores no text and lets no model read them.
                    {source.tdmPolicy && (
                        <>
                            {' '}
                            <TextLink href={source.tdmPolicy} external>
                                Its licensing policy
                            </TextLink>
                        </>
                    )}
                </Notice>
            )}

            <Row>
                <StatTile
                    label={`Items, last ${windowDays} days`}
                    value={source.itemsInWindow}
                    note={`${source.itemsLast24h} in the last 24 h`}
                />
                <StatTile label="Ready" value={source.itemsReady} />
                <StatTile label="In progress" value={source.itemsPending} />
                <StatTile label="Failed" value={source.itemsFailed} />
                <StatTile label="Duplicates" value={source.itemsDuplicate} />
                <StatTile label="No text" value={source.itemsSkipped} />
            </Row>

            <Card>
                <CardHeading>Feed</CardHeading>
                <FactList
                    facts={[
                        { label: 'Health', value: <HealthStatus value={source.health} /> },
                        {
                            label: 'Address',
                            value: (
                                <TextLink href={source.url} external>
                                    {source.url}
                                </TextLink>
                            ),
                        },
                        { label: 'Kind', value: source.kind.toUpperCase() },
                        { label: 'Language', value: source.language || '–' },
                        { label: 'Last fetched', value: fromNow(source.lastFetchedAt, now) },
                        { label: 'Next fetch', value: fromNow(source.nextFetchAt, now) },
                        { label: 'Interval', value: duration(source.fetchIntervalSeconds) },
                        { label: 'Failures in a row', value: source.consecutiveFailures },
                        {
                            label: 'Text and data mining',
                            value: source.tdmReservedAt ? 'Reserved by the rightsholder' : 'No reservation found',
                        },
                    ]}
                />
            </Card>

            <Card>
                <CardHeading>Latest items</CardHeading>
                {items.length > 0 ? (
                    <DataTable columns={columns} rows={rows} minWidth={880} />
                ) : (
                    <p className="body ng-muted">No items yet.</p>
                )}
            </Card>
        </AdminShell>
    );
}
