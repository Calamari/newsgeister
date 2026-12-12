import { Button, Card, DataTable, PageHeader, StatTile } from '@ds';
import { Form, router } from '@inertiajs/react';

import { AdminShell } from '../../../components/AdminShell';
import { FactList } from '../../../components/FactList';
import { CardHeading, Lines, Row } from '../../../components/Layout';
import { Notice } from '../../../components/Notice';
import { ReloadButton } from '../../../components/ReloadButton';
import { HealthStatus, ItemStatus } from '../../../components/SourceStatus';
import { TextLink } from '../../../components/TextLink';
import { duration, fromNow } from '../../../lib/format';
import type { ItemSummary, Paginated, SourceSummary } from '../../../types/admin';

interface Props {
    source: SourceSummary;
    items: ItemSummary[];
    /** The source's failed items, most recently failed first, a page at a time (?failed=2). */
    failed: Paginated<ItemSummary>;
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

const failedColumns = [
    { key: 'item', label: 'Item', width: 55 },
    { key: 'step', label: 'Failed at' },
    { key: 'when', label: 'Failed' },
    { key: 'actions', label: 'Actions', align: 'right' as const },
];

/** Where a failed item failed: its enrichment, or the ingest steps before it. */
function failedAt(item: ItemSummary): string {
    return item.failedStep === 'enrichment' ? 'Enrichment' : item.failedStep || 'Fetch or extract';
}

function runAgain(item: ItemSummary) {
    router.post(`/admin/items/${item.id}/runs`, {}, { preserveScroll: true });
}

/** "Run again" for a failed item: queues the step it failed at again (scoring:backfill --item). */
function RunAgain({ item }: { item: ItemSummary }) {
    return (
        <Button size="sm" aria-label={`Run item #${item.id} again`} onClick={() => runAgain(item)}>
            Run again
        </Button>
    );
}

export default function Show({ source, items, failed, windowDays, now }: Props) {
    const name = source.title || source.url;

    const failedRows = failed.data.map((item) => ({
        item: (
            <Lines>
                <TextLink href={item.url} external>
                    {item.title || item.url}
                </TextLink>
                <span className="meta ng-muted app-break">
                    {[`#${item.id}`, item.error].filter(Boolean).join(' · ')}
                </span>
            </Lines>
        ),
        step: failedAt(item),
        when: fromNow(item.updatedAt, now),
        actions: <RunAgain item={item} />,
    }));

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
        state:
            item.state === 'failed' ? (
                <span className="app-inline">
                    <ItemStatus value={item.state} />
                    <ReloadButton label={`Run item #${item.id} again`} onClick={() => runAgain(item)} />
                </span>
            ) : (
                <ItemStatus value={item.state} />
            ),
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
                        {
                            label: 'Last fetched',
                            value: fromNow(source.lastFetchedAt, now),
                        },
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
                <CardHeading>Pictures</CardHeading>
                <p className="body ng-soft">
                    {source.showImages
                        ? `Shown. In the last ${windowDays} days ${source.imagesReady} stories got their picture and ${source.imagesFailed} pictures couldn’t be used; those stories show the generated cover. Pictures are fetched by our bot and served from our own host.`
                        : 'Off: every story of this source shows the generated cover, no picture is fetched, and the daily purge deletes the stored ones.'}
                </p>
                <div className="app-buttons">
                    <Button
                        onClick={() =>
                            router.patch(
                                `/admin/sources/${source.id}`,
                                { show_images: !source.showImages },
                                { preserveScroll: true },
                            )
                        }
                    >
                        {source.showImages ? 'Turn pictures off' : 'Turn pictures on'}
                    </Button>
                </div>
            </Card>

            {failed.total > 0 && (
                <Card>
                    <CardHeading>Failed items</CardHeading>
                    <p className="meta ng-muted">
                        {failed.total === 1 ? '1 failed item' : `${failed.total} failed items`}
                        {failed.last_page > 1 && ` · page ${failed.current_page} of ${failed.last_page}`}
                        {failed.prev_page_url && (
                            <>
                                {' · '}
                                <TextLink href={failed.prev_page_url}>Previous page</TextLink>
                            </>
                        )}
                        {failed.next_page_url && (
                            <>
                                {' · '}
                                <TextLink href={failed.next_page_url}>Next page</TextLink>
                            </>
                        )}
                        {' · '}
                        Run again queues the step it failed at: its enrichment, or its fetch and extraction.
                    </p>
                    <DataTable columns={failedColumns} rows={failedRows} minWidth={760} />
                </Card>
            )}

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
