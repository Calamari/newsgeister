import { Button, Card, DataTable, PageHeader, SelectField, StatTile } from '@ds';
import { Form, router } from '@inertiajs/react';

import { AdminShell } from '../../../components/AdminShell';
import { FactList } from '../../../components/FactList';
import { CardHeading, Lines, Row } from '../../../components/Layout';
import { Notice } from '../../../components/Notice';
import { ReloadButton } from '../../../components/ReloadButton';
import { HealthStatus, ItemStatus } from '../../../components/SourceStatus';
import { useSourceTexts } from '../../../components/StorySignals';
import { TextLink } from '../../../components/TextLink';
import { useFormat } from '../../../lib/format';
import { useTexts } from '../../../lib/i18n';
import type { ExpansionRun, ItemSummary, Paginated, SourceSummary } from '../../../types/admin';

const texts = {
    en: {
        item: 'Item',
        state: 'State',
        published: 'Published',
        discovered: 'Discovered',
        readingTime: 'Reading time',
        failedAtColumn: 'Failed at',
        failedColumn: 'Failed',
        actions: 'Actions',
        enrichment: 'Enrichment',
        fetchOrExtract: 'Fetch or extract',
        runLabel: (id: number) => `Run item #${id} again`,
        runAgain: 'Run again',
        duplicateOf: (id: number) => `duplicate of #${id}`,
        tdmItem: 'TDM reserved: title and link only',
        all: 'All sources',
        fetchNow: 'Fetch now',
        lastError: (error: string) => `Last error: ${error}`,
        tdm: (found: string, items: number, days: number) =>
            `This source reserves text and data mining (found ${found}; ${items} items in the last ${days} days). NewsGeister keeps the title, the link and an excerpt of the feed entry of its reserved items, stores no text and lets no model read them.`,
        policy: 'Its licensing policy',
        itemsLast: (days: number) => `Items, last ${days} days`,
        last24: (n: number) => `${n} in the last 24 h`,
        ready: 'Ready',
        inProgress: 'In progress',
        duplicates: 'Duplicates',
        noText: 'No text',
        feed: 'Feed',
        health: 'Health',
        address: 'Address',
        kind: 'Kind',
        language: 'Language',
        lastFetched: 'Last fetched',
        nextFetch: 'Next fetch',
        interval: 'Interval',
        failures: 'Failures in a row',
        tdmLabel: 'Text and data mining',
        reserved: 'Reserved by the rightsholder',
        noReservation: 'No reservation found',
        category: 'Category',
        categoryNote: 'The catalogue shows it next to the source.',
        pictures: 'Pictures',
        shown: (days: number, ready: number, failed: number) =>
            `Shown. In the last ${days} days ${ready} stories got their picture and ${failed} pictures couldn’t be used; those stories show the generated cover. Pictures are fetched by our bot and served from our own host.`,
        off: 'Off: every story of this source shows the generated cover, no picture is fetched, and the daily purge deletes the stored ones.',
        turnOff: 'Turn pictures off',
        turnOn: 'Turn pictures on',
        failedItems: 'Failed items',
        failedCount: (n: number) => (n === 1 ? '1 failed item' : `${n} failed items`),
        page: (page: number, of: number) => ` · page ${page} of ${of}`,
        previous: 'Previous page',
        next: 'Next page',
        runNote: 'Run again queues the step it failed at: its enrichment, or its fetch and extraction.',
        latest: 'Latest items',
        none: 'No items yet.',
        digest: 'Digest',
        digestOn: (n: number) =>
            `A digest: each entry is a newsletter issue, which an expander turns into the articles it links to. ${n === 1 ? '1 issue' : `${n} issues`} expanded so far. An issue no expander can expand is held back.`,
        digestOff:
            'Not a digest: each entry is one article. Mark it as a digest if its entries are issues that link to many articles (such as TLDR).',
        markDigest: 'Mark as digest',
        unmarkDigest: 'Not a digest',
        expanders: 'Expanders',
        expansions: 'Recent expansions',
        expansion: (run: ExpansionRun) => `${run.expander || '–'} · ${run.kept} kept · ${run.dropped.length} dropped`,
        expansionFailed: (run: ExpansionRun) => `${run.expander || '–'} · ${run.error || 'kept nothing'}`,
    },
    de: {
        item: 'Eintrag',
        state: 'Zustand',
        published: 'Veröffentlicht',
        discovered: 'Gefunden',
        readingTime: 'Lesezeit',
        failedAtColumn: 'Fehlgeschlagen bei',
        failedColumn: 'Fehlgeschlagen',
        actions: 'Aktionen',
        enrichment: 'Anreicherung',
        fetchOrExtract: 'Abruf oder Extraktion',
        runLabel: (id: number) => `Eintrag #${id} erneut ausführen`,
        runAgain: 'Erneut ausführen',
        duplicateOf: (id: number) => `Duplikat von #${id}`,
        tdmItem: 'TDM-Vorbehalt: nur Titel und Link',
        all: 'Alle Quellen',
        fetchNow: 'Jetzt abrufen',
        lastError: (error: string) => `Letzter Fehler: ${error}`,
        tdm: (found: string, items: number, days: number) =>
            `Diese Quelle behält sich Text- und Data-Mining vor (gefunden ${found}; ${items} Einträge in den letzten ${days} Tagen). NewsGeister speichert von ihren vorbehaltenen Einträgen Titel, Link und einen Auszug des Feed-Eintrags, aber keinen Text, und kein Modell liest sie.`,
        policy: 'Ihre Lizenzbedingungen',
        itemsLast: (days: number) => `Einträge, letzte ${days} Tage`,
        last24: (n: number) => `${n} in den letzten 24 h`,
        ready: 'Fertig',
        inProgress: 'In Arbeit',
        duplicates: 'Duplikate',
        noText: 'Kein Text',
        feed: 'Feed',
        health: 'Zustand',
        address: 'Adresse',
        kind: 'Art',
        language: 'Sprache',
        lastFetched: 'Zuletzt abgerufen',
        nextFetch: 'Nächster Abruf',
        interval: 'Intervall',
        failures: 'Fehler in Folge',
        tdmLabel: 'Text- und Data-Mining',
        reserved: 'Vom Rechteinhaber vorbehalten',
        noReservation: 'Kein Vorbehalt gefunden',
        category: 'Kategorie',
        categoryNote: 'Der Katalog zeigt sie neben der Quelle.',
        pictures: 'Bilder',
        shown: (days: number, ready: number, failed: number) =>
            `Werden gezeigt. In den letzten ${days} Tagen haben ${ready} Artikel ihr Bild bekommen, und ${failed} Bilder waren nicht verwendbar; diese Artikel zeigen das generierte Cover. Bilder ruft unser Bot ab, und wir liefern sie von unserem eigenen Host aus.`,
        off: 'Aus: Jeder Artikel dieser Quelle zeigt das generierte Cover, es werden keine Bilder abgerufen, und die tägliche Bereinigung löscht die gespeicherten.',
        turnOff: 'Bilder ausschalten',
        turnOn: 'Bilder einschalten',
        failedItems: 'Fehlgeschlagene Einträge',
        failedCount: (n: number) => (n === 1 ? '1 fehlgeschlagener Eintrag' : `${n} fehlgeschlagene Einträge`),
        page: (page: number, of: number) => ` · Seite ${page} von ${of}`,
        previous: 'Vorherige Seite',
        next: 'Nächste Seite',
        runNote:
            '„Erneut ausführen“ stellt den Schritt, an dem er gescheitert ist, wieder in die Warteschlange: die Anreicherung oder Abruf und Extraktion.',
        latest: 'Neueste Einträge',
        none: 'Noch keine Einträge.',
        digest: 'Digest',
        digestOn: (n: number) =>
            `Ein Digest: Jeder Eintrag ist eine Newsletter-Ausgabe, die ein Expander in die verlinkten Artikel aufteilt. Bisher ${n === 1 ? '1 Ausgabe' : `${n} Ausgaben`} aufgeteilt. Eine Ausgabe, die kein Expander aufteilen kann, wird zurückgehalten.`,
        digestOff:
            'Kein Digest: Jeder Eintrag ist ein Artikel. Markier die Quelle als Digest, wenn ihre Einträge Ausgaben sind, die auf viele Artikel verlinken (wie TLDR).',
        markDigest: 'Als Digest markieren',
        unmarkDigest: 'Kein Digest',
        expanders: 'Expander',
        expansions: 'Letzte Aufteilungen',
        expansion: (run: ExpansionRun) =>
            `${run.expander || '–'} · ${run.kept} behalten · ${run.dropped.length} weggelassen`,
        expansionFailed: (run: ExpansionRun) => `${run.expander || '–'} · ${run.error || 'nichts behalten'}`,
    },
};

type Texts = (typeof texts)['en'];

interface Props {
    source: SourceSummary;
    items: ItemSummary[];
    /** The source's failed items, most recently failed first, a page at a time (?failed=2). */
    failed: Paginated<ItemSummary>;
    /** The source's latest expander runs, when it is a digest. */
    expansions: ExpansionRun[];
    windowDays: number;
    now: string;
}

/** Where a failed item failed: its enrichment, or the ingest steps before it. */
function failedAt(item: ItemSummary, t: Texts): string {
    return item.failedStep === 'enrichment' ? t.enrichment : item.failedStep || t.fetchOrExtract;
}

function runAgain(item: ItemSummary) {
    router.post(`/admin/items/${item.id}/runs`, {}, { preserveScroll: true });
}

/** "Run again" for a failed item: queues the step it failed at again (scoring:backfill --item). */
function RunAgain({ item }: { item: ItemSummary }) {
    const t = useTexts(texts);

    return (
        <Button size="sm" aria-label={t.runLabel(item.id)} onClick={() => runAgain(item)}>
            {t.runAgain}
        </Button>
    );
}

export default function Show({ source, items, failed, expansions, windowDays, now }: Props) {
    const t = useTexts(texts);
    const { fromNow, duration } = useFormat();
    const { categoryLabel, categories } = useSourceTexts();
    const name = source.title || source.url;
    const columns = [
        { key: 'item', label: t.item, width: 50 },
        { key: 'state', label: t.state },
        { key: 'published', label: t.published },
        { key: 'discovered', label: t.discovered },
        { key: 'minutes', label: t.readingTime, align: 'right' as const },
    ];
    const failedColumns = [
        { key: 'item', label: t.item, width: 55 },
        { key: 'step', label: t.failedAtColumn },
        { key: 'when', label: t.failedColumn },
        { key: 'actions', label: t.actions, align: 'right' as const },
    ];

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
        step: failedAt(item, t),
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
                        item.duplicateOf !== null && t.duplicateOf(item.duplicateOf),
                        item.tdmReserved && t.tdmItem,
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
                    <ReloadButton label={t.runLabel(item.id)} onClick={() => runAgain(item)} />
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
                subtitle={<TextLink href="/admin/sources">{t.all}</TextLink>}
                actions={
                    <Form action={`/admin/sources/${source.id}/fetches`} method="post">
                        {({ processing }) => (
                            <Button type="submit" variant="primary" disabled={processing || source.health === 'paused'}>
                                {t.fetchNow}
                            </Button>
                        )}
                    </Form>
                }
            />

            {source.lastError && <Notice status="warn">{t.lastError(source.lastError)}</Notice>}
            {source.tdmReservedAt && (
                <Notice status="warn">
                    {t.tdm(fromNow(source.tdmReservedAt, now), source.itemsReserved, windowDays)}
                    {source.tdmPolicy && (
                        <>
                            {' '}
                            <TextLink href={source.tdmPolicy} external>
                                {t.policy}
                            </TextLink>
                        </>
                    )}
                </Notice>
            )}

            <Row>
                <StatTile
                    label={t.itemsLast(windowDays)}
                    value={source.itemsInWindow}
                    note={t.last24(source.itemsLast24h)}
                />
                <StatTile label={t.ready} value={source.itemsReady} />
                <StatTile label={t.inProgress} value={source.itemsPending} />
                <StatTile label={t.failedColumn} value={source.itemsFailed} />
                <StatTile label={t.duplicates} value={source.itemsDuplicate} />
                <StatTile label={t.noText} value={source.itemsSkipped} />
            </Row>

            <Card>
                <CardHeading>{t.feed}</CardHeading>
                <FactList
                    facts={[
                        { label: t.health, value: <HealthStatus value={source.health} /> },
                        {
                            label: t.address,
                            value: (
                                <TextLink href={source.url} external>
                                    {source.url}
                                </TextLink>
                            ),
                        },
                        { label: t.kind, value: source.kind.toUpperCase() },
                        { label: t.language, value: source.language || '–' },
                        { label: t.lastFetched, value: fromNow(source.lastFetchedAt, now) },
                        { label: t.nextFetch, value: fromNow(source.nextFetchAt, now) },
                        { label: t.interval, value: duration(source.fetchIntervalSeconds) },
                        { label: t.failures, value: source.consecutiveFailures },
                        { label: t.tdmLabel, value: source.tdmReservedAt ? t.reserved : t.noReservation },
                    ]}
                />
            </Card>

            <Card>
                <div className="app-stack app-stack--tight">
                    <SelectField
                        label={t.category}
                        value={source.category || 'none'}
                        options={[{ value: 'none', label: categoryLabel('') }, ...categories]}
                        onChange={(event) =>
                            router.patch(
                                `/admin/sources/${source.id}`,
                                { category: event.target.value },
                                { preserveScroll: true },
                            )
                        }
                    />
                    <p className="meta ng-muted">{t.categoryNote}</p>
                </div>
            </Card>

            <Card>
                <CardHeading>{t.pictures}</CardHeading>
                <p className="body ng-soft">
                    {source.showImages ? t.shown(windowDays, source.imagesReady, source.imagesFailed) : t.off}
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
                        {source.showImages ? t.turnOff : t.turnOn}
                    </Button>
                </div>
            </Card>

            <Card>
                <CardHeading>{t.digest}</CardHeading>
                <p className="body ng-soft">{source.isDigest ? t.digestOn(source.itemsExpanded) : t.digestOff}</p>
                <div className="app-buttons">
                    <Button
                        onClick={() =>
                            router.patch(
                                `/admin/sources/${source.id}`,
                                { is_digest: !source.isDigest },
                                { preserveScroll: true },
                            )
                        }
                    >
                        {source.isDigest ? t.unmarkDigest : t.markDigest}
                    </Button>
                    <TextLink href="/admin/expanders">{t.expanders}</TextLink>
                </div>
                {expansions.length > 0 && (
                    <>
                        <CardHeading as="h3">{t.expansions}</CardHeading>
                        <ul className="app-stack app-stack--tight">
                            {expansions.map((run) => (
                                <li key={run.id}>
                                    <Lines>
                                        <span className="app-inline">
                                            <ItemStatus value={run.itemState} />
                                            <TextLink href={run.itemUrl} external>
                                                {run.itemTitle || run.itemUrl}
                                            </TextLink>
                                        </span>
                                        <span className="meta ng-muted app-break">
                                            {run.outcome === 'expanded' ? t.expansion(run) : t.expansionFailed(run)}
                                            {' · '}
                                            {fromNow(run.ranAt, now)}
                                        </span>
                                    </Lines>
                                </li>
                            ))}
                        </ul>
                    </>
                )}
            </Card>

            {failed.total > 0 && (
                <Card>
                    <CardHeading>{t.failedItems}</CardHeading>
                    <p className="meta ng-muted">
                        {t.failedCount(failed.total)}
                        {failed.last_page > 1 && t.page(failed.current_page, failed.last_page)}
                        {failed.prev_page_url && (
                            <>
                                {' · '}
                                <TextLink href={failed.prev_page_url}>{t.previous}</TextLink>
                            </>
                        )}
                        {failed.next_page_url && (
                            <>
                                {' · '}
                                <TextLink href={failed.next_page_url}>{t.next}</TextLink>
                            </>
                        )}
                        {' · '}
                        {t.runNote}
                    </p>
                    <DataTable columns={failedColumns} rows={failedRows} minWidth={760} />
                </Card>
            )}

            <Card>
                <CardHeading>{t.latest}</CardHeading>
                {items.length > 0 ? (
                    <DataTable columns={columns} rows={rows} minWidth={880} />
                ) : (
                    <p className="body ng-muted">{t.none}</p>
                )}
            </Card>
        </AdminShell>
    );
}
