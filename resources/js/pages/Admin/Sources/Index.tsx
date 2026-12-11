import { Card, Chip, DataTable, PageHeader } from '@ds';

import { AdminShell } from '../../../components/AdminShell';
import { Lines } from '../../../components/Layout';
import { HealthStatus } from '../../../components/SourceStatus';
import { TextLink } from '../../../components/TextLink';
import { count, duration, fromNow } from '../../../lib/format';
import type { SourceSummary } from '../../../types/admin';

interface Props {
    sources: SourceSummary[];
    windowDays: number;
    now: string;
}

const columns = (windowDays: number) => [
    { key: 'source', label: 'Source', width: 30 },
    { key: 'kind', label: 'Kind' },
    { key: 'health', label: 'Health' },
    { key: 'fetched', label: 'Last fetched' },
    { key: 'next', label: 'Next fetch' },
    { key: 'total', label: `Items, ${windowDays} d`, align: 'right' as const },
    { key: 'day', label: 'Last 24 h', align: 'right' as const },
    { key: 'ready', label: 'Ready', align: 'right' as const },
    { key: 'failed', label: 'Failed', align: 'right' as const },
    { key: 'duplicates', label: 'Duplicates', align: 'right' as const },
    { key: 'skipped', label: 'No text', align: 'right' as const },
];

export default function Index({ sources, windowDays, now }: Props) {
    const failing = sources.filter((source) => source.health !== 'ok').length;
    const items = sources.reduce((sum, source) => sum + source.itemsInWindow, 0);

    const rows = sources.map((source) => ({
        source: (
            <Lines>
                <TextLink href={`/admin/sources/${source.id}`}>{source.title || source.url}</TextLink>
                <span className="meta ng-muted">{source.url}</span>
                {source.lastError && <span className="meta ng-muted">Last error: {source.lastError}</span>}
                {source.tdmReservedAt && (
                    <span className="meta ng-muted">
                        Reserves text and data mining since {fromNow(source.tdmReservedAt, now)}: title, link and
                        excerpt only
                    </span>
                )}
            </Lines>
        ),
        kind: <Chip>{source.kind.toUpperCase()}</Chip>,
        health: <HealthStatus value={source.health} />,
        fetched: fromNow(source.lastFetchedAt, now),
        next: (
            <Lines>
                <span>{fromNow(source.nextFetchAt, now)}</span>
                <span className="meta ng-muted">every {duration(source.fetchIntervalSeconds)}</span>
            </Lines>
        ),
        total: source.itemsInWindow,
        day: source.itemsLast24h,
        ready: source.itemsReady,
        failed: source.itemsFailed,
        duplicates: source.itemsDuplicate,
        skipped: source.itemsSkipped,
    }));

    return (
        <AdminShell title="Sources">
            <PageHeader
                title="Sources"
                subtitle={[
                    count(sources.length, 'source'),
                    `${failing} not healthy`,
                    `${count(items, 'item')} in the last ${windowDays} days`,
                ].join(' · ')}
            />
            <Card padding="none">
                {sources.length > 0 ? (
                    <DataTable columns={columns(windowDays)} rows={rows} minWidth={1040} />
                ) : (
                    <p className="body app-empty">No sources yet. Run make seed to load the seed feeds.</p>
                )}
            </Card>
        </AdminShell>
    );
}
