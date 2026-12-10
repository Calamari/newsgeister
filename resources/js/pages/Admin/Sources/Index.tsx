import { Card, Chip, DataTable, PageHeader } from '@ds';

import { AdminShell } from '../../../components/AdminShell';
import { Lines } from '../../../components/Layout';
import { HealthStatus } from '../../../components/SourceStatus';
import { TextLink } from '../../../components/TextLink';
import { count, duration, fromNow } from '../../../lib/format';
import type { SourceSummary } from '../../../types/admin';

interface Props {
    sources: SourceSummary[];
    now: string;
}

const columns = [
    { key: 'source', label: 'Source', width: 30 },
    { key: 'kind', label: 'Kind' },
    { key: 'health', label: 'Health' },
    { key: 'fetched', label: 'Last fetched' },
    { key: 'next', label: 'Next fetch' },
    { key: 'total', label: 'Items', align: 'right' as const },
    { key: 'day', label: 'Last 24 h', align: 'right' as const },
    { key: 'ready', label: 'Ready', align: 'right' as const },
    { key: 'failed', label: 'Failed', align: 'right' as const },
    { key: 'duplicates', label: 'Duplicates', align: 'right' as const },
];

export default function Index({ sources, now }: Props) {
    const failing = sources.filter((source) => source.health !== 'ok').length;
    const items = sources.reduce((sum, source) => sum + source.itemsTotal, 0);

    const rows = sources.map((source) => ({
        source: (
            <Lines>
                <TextLink href={`/admin/sources/${source.id}`}>{source.title || source.url}</TextLink>
                <span className="meta ng-muted">{source.url}</span>
                {source.lastError && <span className="meta ng-muted">Last error: {source.lastError}</span>}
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
        total: source.itemsTotal,
        day: source.itemsLast24h,
        ready: source.itemsReady,
        failed: source.itemsFailed,
        duplicates: source.itemsDuplicate,
    }));

    return (
        <AdminShell title="Sources">
            <PageHeader
                title="Sources"
                subtitle={[count(sources.length, 'source'), `${failing} not healthy`, count(items, 'item')].join(' · ')}
            />
            <Card padding="none">
                {sources.length > 0 ? (
                    <DataTable columns={columns} rows={rows} minWidth={1040} />
                ) : (
                    <p className="body app-empty">No sources yet. Run make seed to load the seed feeds.</p>
                )}
            </Card>
        </AdminShell>
    );
}
