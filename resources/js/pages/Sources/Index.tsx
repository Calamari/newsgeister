import { Button, Card, Chip, DataTable, IconButton, PageHeader, TextField } from '@ds';
import { router } from '@inertiajs/react';
import { useState } from 'react';
import type { FormEvent } from 'react';

import { CardHeading, Lines, Row } from '../../components/Layout';
import { HealthStatus } from '../../components/SourceStatus';
import { StorySignals, useSourceTexts } from '../../components/StorySignals';
import { UserShell } from '../../components/UserShell';
import { useTexts } from '../../lib/i18n';
import type { SourceRow } from '../../types/sources';

const texts = {
    en: {
        pausedByYou: 'Paused by you',
        source: 'Source',
        category: 'Category',
        week: 'Stories a week',
        signals: 'Average signals',
        status: 'Status',
        actions: 'Actions',
        resume: (title: string) => `Resume ${title}`,
        pause: (title: string) => `Pause ${title}`,
        remove: (title: string) => `Remove ${title}`,
        add: 'Add',
        noMatchMine: 'None of your sources matches the search.',
        noneYet: 'You have no sources yet. Add one, or pick from the catalogue.',
        title: 'Sources',
        subtitle: (count: number, stories: number) =>
            `${count} ${count === 1 ? 'source' : 'sources'} · ${stories} stories in the last 7 days`,
        searchMine: 'Search your sources',
        addSource: 'Add a source',
        catalogue: 'Browse the catalogue',
        popular: 'Popular in the catalogue',
        averages: 'Signals are averages over each source’s last 20 stories.',
        perWeek: (n: number) => `${n} stories a week`,
        else: 'Something else?',
        elseText:
            'Paste any feed or page address, or browse the catalogue of sources that are already being read here.',
    },
    de: {
        pausedByYou: 'Von dir pausiert',
        source: 'Quelle',
        category: 'Kategorie',
        week: 'Artikel pro Woche',
        signals: 'Durchschnittliche Signale',
        status: 'Status',
        actions: 'Aktionen',
        resume: (title: string) => `${title} fortsetzen`,
        pause: (title: string) => `${title} pausieren`,
        remove: (title: string) => `${title} entfernen`,
        add: 'Hinzufügen',
        noMatchMine: 'Keine deiner Quellen passt zur Suche.',
        noneYet: 'Du hast noch keine Quellen. Füge eine hinzu oder such dir eine im Katalog aus.',
        title: 'Quellen',
        subtitle: (count: number, stories: number) =>
            `${count} ${count === 1 ? 'Quelle' : 'Quellen'} · ${stories} Artikel in den letzten 7 Tagen`,
        searchMine: 'Deine Quellen durchsuchen',
        addSource: 'Quelle hinzufügen',
        catalogue: 'Katalog ansehen',
        popular: 'Beliebt im Katalog',
        averages: 'Die Signale sind Durchschnitte über die letzten 20 Artikel jeder Quelle.',
        perWeek: (n: number) => `${n} Artikel pro Woche`,
        else: 'Etwas anderes?',
        elseText:
            'Füge eine beliebige Feed- oder Seitenadresse ein oder durchsuche den Katalog der Quellen, die hier schon gelesen werden.',
    },
};

interface Props {
    q: string;
    count: number;
    storiesThisWeek: number;
    sources: SourceRow[];
    popular: SourceRow[];
}

function subscribe(source: SourceRow) {
    router.post('/subscriptions', { sourceId: source.id, mode: 'filter', topics: '' }, { preserveScroll: true });
}

function SourceName({ source }: { source: SourceRow }) {
    return (
        <Lines>
            <span className="body-strong">{source.title}</span>
            <span className="meta ng-muted app-break">{source.url.replace(/^https?:\/\//, '')}</span>
        </Lines>
    );
}

function Status({ source }: { source: SourceRow }) {
    const t = useTexts(texts);
    if (source.paused) {
        return <Chip>{t.pausedByYou}</Chip>;
    }

    return <HealthStatus value={source.health} />;
}

function MySources({ sources }: { sources: SourceRow[] }) {
    const t = useTexts(texts);
    const { categoryLabel, signalText } = useSourceTexts();

    return (
        <DataTable
            minWidth={760}
            columns={[
                { key: 'source', label: t.source, width: 30 },
                { key: 'category', label: t.category },
                { key: 'week', label: t.week, align: 'right' },
                { key: 'signals', label: t.signals },
                { key: 'status', label: t.status },
                { key: 'actions', label: t.actions, align: 'right' },
            ]}
            rows={sources.map((source) => ({
                source: <SourceName source={source} />,
                category: source.category ? (
                    <Chip>{categoryLabel(source.category)}</Chip>
                ) : (
                    <span className="meta ng-muted">–</span>
                ),
                week: source.storiesPerWeek,
                signals: signalText(source.signals),
                status: <Status source={source} />,
                actions: (
                    <div className="app-actions">
                        <IconButton
                            icon={source.paused ? 'plus' : 'pause'}
                            label={source.paused ? t.resume(source.title) : t.pause(source.title)}
                            onClick={() =>
                                router.patch(
                                    `/subscriptions/${source.id}`,
                                    { paused: !source.paused },
                                    { preserveScroll: true },
                                )
                            }
                        />
                        <IconButton
                            icon="trash"
                            label={t.remove(source.title)}
                            onClick={() => router.delete(`/subscriptions/${source.id}`, { preserveScroll: true })}
                        />
                    </div>
                ),
            }))}
        />
    );
}

export default function Index({ q, count, storiesThisWeek, sources, popular }: Props) {
    const t = useTexts(texts);
    const { categoryLabel, readersText } = useSourceTexts();
    const [search, setSearch] = useState(q);

    function submitSearch(event: FormEvent) {
        event.preventDefault();
        router.get('/sources', { q: search || undefined }, { preserveState: true, replace: true });
    }

    const empty = q ? t.noMatchMine : t.noneYet;

    return (
        <UserShell title={t.title} area="sources">
            <PageHeader
                title={t.title}
                subtitle={t.subtitle(count, storiesThisWeek)}
                actions={
                    <>
                        <form onSubmit={submitSearch} role="search">
                            <TextField
                                label={t.searchMine}
                                hideLabel
                                type="search"
                                placeholder={t.searchMine}
                                value={search}
                                onChange={(event) => setSearch(event.target.value)}
                            />
                        </form>
                        <Button href="/sources/catalogue">{t.catalogue}</Button>
                        <Button variant="primary" icon="plus" href="/sources/add">
                            {t.addSource}
                        </Button>
                    </>
                }
            />
            <Card padding="none">
                {sources.length === 0 ? <p className="body app-empty">{empty}</p> : <MySources sources={sources} />}
            </Card>
            {popular.length > 0 && (
                <>
                    <div>
                        <h2 className="title-section app-cardhead app-flush">{t.popular}</h2>
                        <p className="meta ng-muted">{t.averages}</p>
                    </div>
                    <Row>
                        {popular.map((source) => (
                            <Card key={source.id}>
                                <div className="app-stack app-stack--tight">
                                    <div className="app-cardtop">
                                        <CardHeading as="h3">{source.title}</CardHeading>
                                        {source.category && <Chip>{categoryLabel(source.category)}</Chip>}
                                    </div>
                                    <p className="meta ng-muted">
                                        {readersText(source)} · {t.perWeek(source.storiesPerWeek)}
                                    </p>
                                    <StorySignals
                                        signals={{
                                            facts: source.signals.facts,
                                            hype: source.signals.hype,
                                            ai: source.signals.ai,
                                            aiUnsure: false,
                                        }}
                                    />
                                    <Button icon="plus" onClick={() => subscribe(source)}>
                                        {t.add}
                                    </Button>
                                </div>
                            </Card>
                        ))}
                        <Card className="app-dashed">
                            <div className="app-stack app-stack--tight">
                                <CardHeading as="h3">{t.else}</CardHeading>
                                <p className="body ng-soft">{t.elseText}</p>
                                <div>
                                    <Button icon="plus" href="/sources/add">
                                        {t.addSource}
                                    </Button>
                                </div>
                            </div>
                        </Card>
                    </Row>
                </>
            )}
        </UserShell>
    );
}
