import { Button, Card, Chip, DataTable, PageHeader } from '@ds';
import { router } from '@inertiajs/react';
import { useState } from 'react';

import { AdminShell } from '../../../components/AdminShell';
import { BulkBar, RowCheck } from '../../../components/BulkActions';
import { Dialog } from '../../../components/Dialog';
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
    { key: 'pick', label: 'Select' },
    { key: 'source', label: 'Source', width: 30 },
    { key: 'readers', label: 'Readers', align: 'right' as const },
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

    const [picked, setPicked] = useState<Set<number>>(new Set());
    const [confirming, setConfirming] = useState(false);
    const [busy, setBusy] = useState(false);
    // Sources deleted meanwhile (by another admin) drop out of the selection.
    const selection = sources.filter((source) => picked.has(source.id));
    const failedItems = selection.reduce((sum, source) => sum + source.failedItems, 0);
    const readers = selection.reduce((sum, source) => sum + source.readers + source.pausedReaders, 0);

    function pick(id: number, on: boolean) {
        const next = new Set(picked);
        if (on) {
            next.add(id);
        } else {
            next.delete(id);
        }
        setPicked(next);
    }

    function retryFailed() {
        setBusy(true);
        router.post(
            '/admin/sources/item-runs',
            { sources: selection.map((source) => source.id) },
            { preserveScroll: true, onFinish: () => setBusy(false) },
        );
    }

    function destroy() {
        setBusy(true);
        router.delete('/admin/sources', {
            data: { sources: selection.map((source) => source.id) },
            preserveScroll: true,
            onSuccess: () => setPicked(new Set()),
            onFinish: () => {
                setBusy(false);
                setConfirming(false);
            },
        });
    }

    const rows = sources.map((source) => ({
        pick: (
            <RowCheck
                label={`Select ${source.title || source.url}`}
                checked={picked.has(source.id)}
                onChange={(on) => pick(source.id, on)}
            />
        ),
        readers: (
            <Lines>
                <span>{source.readers}</span>
                {source.pausedReaders > 0 && <span className="meta ng-muted">{source.pausedReaders} paused</span>}
            </Lines>
        ),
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
            {sources.length > 0 && (
                <BulkBar
                    selected={`${count(selection.length, 'source')} selected`}
                    all={selection.length === sources.length}
                    onAll={(on) => setPicked(on ? new Set(sources.map((source) => source.id)) : new Set())}
                    any={selection.length > 0}
                >
                    {failedItems > 0 && (
                        <Button size="sm" disabled={busy} onClick={retryFailed}>
                            Retry {count(failedItems, 'failed item')}
                        </Button>
                    )}
                    <Button size="sm" variant="danger" disabled={busy} onClick={() => setConfirming(true)}>
                        Delete
                    </Button>
                </BulkBar>
            )}
            <Card padding="none">
                {sources.length > 0 ? (
                    <DataTable columns={columns(windowDays)} rows={rows} rowHeader="source" minWidth={1120} />
                ) : (
                    <p className="body app-empty">No sources yet. Run make seed to load the seed feeds.</p>
                )}
            </Card>
            <Dialog
                open={confirming}
                title={selection.length === 1 ? 'Delete this source?' : `Delete ${selection.length} sources?`}
                onClose={() => setConfirming(false)}
            >
                <p className="body">
                    {selection.length === 1 ? `${selection[0].title || selection[0].url} is` : 'They are'} deleted with
                    all {selection.length === 1 ? 'its' : 'their'} stories. The saves, votes, recommendations and eval
                    samples of those stories and the readers’ statistics for {selection.length === 1 ? 'it' : 'them'} go
                    too. {readers > 0 && `${count(readers, 'subscription')} ${readers === 1 ? 'ends' : 'end'}. `}This
                    can’t be undone.
                </p>
                <div className="app-buttons">
                    <Button variant="danger" disabled={busy} onClick={destroy}>
                        Delete
                    </Button>
                    <Button onClick={() => setConfirming(false)}>Cancel</Button>
                </div>
            </Dialog>
        </AdminShell>
    );
}
