import { Button, Card, Chip, DataTable, PageHeader } from '@ds';
import { router } from '@inertiajs/react';
import { useState } from 'react';

import { AdminShell } from '../../../components/AdminShell';
import { BulkBar, RowCheck } from '../../../components/BulkActions';
import { Dialog } from '../../../components/Dialog';
import { Lines } from '../../../components/Layout';
import { HealthStatus } from '../../../components/SourceStatus';
import { TextLink } from '../../../components/TextLink';
import { useFormat } from '../../../lib/format';
import { useTexts } from '../../../lib/i18n';
import type { SourceSummary } from '../../../types/admin';

const texts = {
    en: {
        columns: {
            pick: 'Select',
            source: 'Source',
            readers: 'Readers',
            kind: 'Kind',
            health: 'Health',
            fetched: 'Last fetched',
            next: 'Next fetch',
            day: 'Last 24 h',
            ready: 'Ready',
            failed: 'Failed',
            duplicates: 'Duplicates',
            skipped: 'No text',
        },
        items: (days: number) => `Items, ${days} d`,
        select: (name: string) => `Select ${name}`,
        paused: (n: number) => `${n} paused`,
        lastError: (error: string) => `Last error: ${error}`,
        tdm: (since: string) => `Reserves text and data mining since ${since}: title, link and excerpt only`,
        every: (interval: string) => `every ${interval}`,
        title: 'Sources',
        source: ['source', 'sources'] as [string, string],
        item: ['item', 'items'] as [string, string],
        failedItem: ['failed item', 'failed items'] as [string, string],
        subscription: ['subscription', 'subscriptions'] as [string, string],
        notHealthy: (n: number) => `${n} not healthy`,
        inLast: (items: string, days: number) => `${items} in the last ${days} days`,
        selected: (sources: string) => `${sources} selected`,
        retry: (items: string) => `Retry ${items}`,
        delete: 'Delete',
        none: 'No sources yet. Run make seed to load the seed feeds.',
        confirmOne: 'Delete this source?',
        confirmMany: (n: number) => `Delete ${n} sources?`,
        warning: (one: string | null, readers: string, ending: number) =>
            `${one ? `${one} is` : 'They are'} deleted with all ${one ? 'its' : 'their'} stories. The saves, votes, recommendations and eval samples of those stories and the readers’ statistics for ${one ? 'it' : 'them'} go too. ${ending > 0 ? `${readers} ${ending === 1 ? 'ends' : 'end'}. ` : ''}This can’t be undone.`,
        cancel: 'Cancel',
    },
    de: {
        columns: {
            pick: 'Auswählen',
            source: 'Quelle',
            readers: 'Leser',
            kind: 'Art',
            health: 'Zustand',
            fetched: 'Zuletzt abgerufen',
            next: 'Nächster Abruf',
            day: 'Letzte 24 h',
            ready: 'Fertig',
            failed: 'Fehlgeschlagen',
            duplicates: 'Duplikate',
            skipped: 'Kein Text',
        },
        items: (days: number) => `Einträge, ${days} T.`,
        select: (name: string) => `${name} auswählen`,
        paused: (n: number) => `${n} pausiert`,
        lastError: (error: string) => `Letzter Fehler: ${error}`,
        tdm: (since: string) => `Behält sich Text- und Data-Mining vor, seit ${since}: nur Titel, Link und Auszug`,
        every: (interval: string) => `alle ${interval}`,
        title: 'Quellen',
        source: ['Quelle', 'Quellen'] as [string, string],
        item: ['Eintrag', 'Einträge'] as [string, string],
        failedItem: ['fehlgeschlagenen Eintrag', 'fehlgeschlagene Einträge'] as [string, string],
        subscription: ['Abonnement', 'Abonnements'] as [string, string],
        notHealthy: (n: number) => `${n} mit Problemen`,
        inLast: (items: string, days: number) => `${items} in den letzten ${days} Tagen`,
        selected: (sources: string) => `${sources} ausgewählt`,
        retry: (items: string) => `${items} erneut versuchen`,
        delete: 'Löschen',
        none: 'Noch keine Quellen. Führe make seed aus, um die Start-Feeds zu laden.',
        confirmOne: 'Diese Quelle löschen?',
        confirmMany: (n: number) => `${n} Quellen löschen?`,
        warning: (one: string | null, readers: string, ending: number) =>
            `${one ? `${one} wird` : 'Sie werden'} mit allen ${one ? 'seinen' : 'ihren'} Artikeln gelöscht. Gemerkte Artikel, Bewertungen, Empfehlungen und Eval-Stichproben dieser Artikel und die Leserstatistiken ${one ? 'der Quelle' : 'der Quellen'} verschwinden ebenfalls. ${ending > 0 ? `${readers} ${ending === 1 ? 'endet' : 'enden'}. ` : ''}Das lässt sich nicht rückgängig machen.`,
        cancel: 'Abbrechen',
    },
};

interface Props {
    sources: SourceSummary[];
    windowDays: number;
    now: string;
}

export default function Index({ sources, windowDays, now }: Props) {
    const t = useTexts(texts);
    const format = useFormat();
    const { fromNow, duration } = format;
    const count = (n: number, [one, many]: readonly [string, string]) => format.count(n, one, many);
    const c = t.columns;
    const columns = [
        { key: 'pick', label: c.pick },
        { key: 'source', label: c.source, width: 30 },
        { key: 'readers', label: c.readers, align: 'right' as const },
        { key: 'kind', label: c.kind },
        { key: 'health', label: c.health },
        { key: 'fetched', label: c.fetched },
        { key: 'next', label: c.next },
        { key: 'total', label: t.items(windowDays), align: 'right' as const },
        { key: 'day', label: c.day, align: 'right' as const },
        { key: 'ready', label: c.ready, align: 'right' as const },
        { key: 'failed', label: c.failed, align: 'right' as const },
        { key: 'duplicates', label: c.duplicates, align: 'right' as const },
        { key: 'skipped', label: c.skipped, align: 'right' as const },
    ];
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
                label={t.select(source.title || source.url)}
                checked={picked.has(source.id)}
                onChange={(on) => pick(source.id, on)}
            />
        ),
        readers: (
            <Lines>
                <span>{source.readers}</span>
                {source.pausedReaders > 0 && <span className="meta ng-muted">{t.paused(source.pausedReaders)}</span>}
            </Lines>
        ),
        source: (
            <Lines>
                <TextLink href={`/admin/sources/${source.id}`}>{source.title || source.url}</TextLink>
                <span className="meta ng-muted">{source.url}</span>
                {source.lastError && <span className="meta ng-muted">{t.lastError(source.lastError)}</span>}
                {source.tdmReservedAt && (
                    <span className="meta ng-muted">{t.tdm(fromNow(source.tdmReservedAt, now))}</span>
                )}
            </Lines>
        ),
        kind: <Chip>{source.kind.toUpperCase()}</Chip>,
        health: <HealthStatus value={source.health} />,
        fetched: fromNow(source.lastFetchedAt, now),
        next: (
            <Lines>
                <span>{fromNow(source.nextFetchAt, now)}</span>
                <span className="meta ng-muted">{t.every(duration(source.fetchIntervalSeconds))}</span>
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
        <AdminShell title={t.title}>
            <PageHeader
                title={t.title}
                subtitle={[
                    count(sources.length, t.source),
                    t.notHealthy(failing),
                    t.inLast(count(items, t.item), windowDays),
                ].join(' · ')}
            />
            {sources.length > 0 && (
                <BulkBar
                    selected={t.selected(count(selection.length, t.source))}
                    all={selection.length === sources.length}
                    onAll={(on) => setPicked(on ? new Set(sources.map((source) => source.id)) : new Set())}
                    any={selection.length > 0}
                >
                    {failedItems > 0 && (
                        <Button size="sm" disabled={busy} onClick={retryFailed}>
                            {t.retry(count(failedItems, t.failedItem))}
                        </Button>
                    )}
                    <Button size="sm" variant="danger" disabled={busy} onClick={() => setConfirming(true)}>
                        {t.delete}
                    </Button>
                </BulkBar>
            )}
            <Card padding="none">
                {sources.length > 0 ? (
                    <DataTable columns={columns} rows={rows} rowHeader="source" minWidth={1120} />
                ) : (
                    <p className="body app-empty">{t.none}</p>
                )}
            </Card>
            <Dialog
                open={confirming}
                title={selection.length === 1 ? t.confirmOne : t.confirmMany(selection.length)}
                onClose={() => setConfirming(false)}
            >
                <p className="body">
                    {t.warning(
                        selection.length === 1 ? selection[0].title || selection[0].url : null,
                        count(readers, t.subscription),
                        readers,
                    )}
                </p>
                <div className="app-buttons">
                    <Button variant="danger" disabled={busy} onClick={destroy}>
                        {t.delete}
                    </Button>
                    <Button onClick={() => setConfirming(false)}>{t.cancel}</Button>
                </div>
            </Dialog>
        </AdminShell>
    );
}
