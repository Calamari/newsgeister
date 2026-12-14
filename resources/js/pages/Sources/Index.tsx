import { Button, Card, Chip, DataTable, IconButton, PageHeader, SegmentedControl, TextField } from '@ds';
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
        type: 'Type',
        week: 'Stories a week',
        signals: 'Average signals',
        status: 'Status',
        actions: 'Actions',
        readers: 'Readers',
        resume: (title: string) => `Resume ${title}`,
        pause: (title: string) => `Pause ${title}`,
        remove: (title: string) => `Remove ${title}`,
        inYours: 'In your sources',
        add: 'Add',
        noMatchMine: 'None of your sources matches the search.',
        noneYet: 'You have no sources yet. Add one, or pick from the catalogue.',
        noMatch: 'No source in the catalogue matches the search.',
        title: 'Sources',
        subtitle: (count: number, stories: number) =>
            `${count} ${count === 1 ? 'source' : 'sources'} · ${stories} stories in the last 7 days`,
        searchMine: 'Search your sources',
        searchCatalogue: 'Search the catalogue',
        addSource: 'Add a source',
        which: 'Which sources',
        mine: (count: number) => `My sources · ${count}`,
        catalogue: 'Catalogue',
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
        type: 'Typ',
        week: 'Artikel pro Woche',
        signals: 'Durchschnittliche Signale',
        status: 'Status',
        actions: 'Aktionen',
        readers: 'Leser',
        resume: (title: string) => `${title} fortsetzen`,
        pause: (title: string) => `${title} pausieren`,
        remove: (title: string) => `${title} entfernen`,
        inYours: 'In deinen Quellen',
        add: 'Hinzufügen',
        noMatchMine: 'Keine deiner Quellen passt zur Suche.',
        noneYet: 'Du hast noch keine Quellen. Füge eine hinzu oder such dir eine im Katalog aus.',
        noMatch: 'Keine Quelle im Katalog passt zur Suche.',
        title: 'Quellen',
        subtitle: (count: number, stories: number) =>
            `${count} ${count === 1 ? 'Quelle' : 'Quellen'} · ${stories} Artikel in den letzten 7 Tagen`,
        searchMine: 'Deine Quellen durchsuchen',
        searchCatalogue: 'Katalog durchsuchen',
        addSource: 'Quelle hinzufügen',
        which: 'Welche Quellen',
        mine: (count: number) => `Meine Quellen · ${count}`,
        catalogue: 'Katalog',
        popular: 'Beliebt im Katalog',
        averages: 'Die Signale sind Durchschnitte über die letzten 20 Artikel jeder Quelle.',
        perWeek: (n: number) => `${n} Artikel pro Woche`,
        else: 'Etwas anderes?',
        elseText:
            'Füge eine beliebige Feed- oder Seitenadresse ein oder durchsuche den Katalog der Quellen, die hier schon gelesen werden.',
    },
};

interface Props {
    tab: 'mine' | 'catalogue';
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
    const { kindLabel, signalText } = useSourceTexts();

    return (
        <DataTable
            minWidth={760}
            columns={[
                { key: 'source', label: t.source, width: 30 },
                { key: 'type', label: t.type },
                { key: 'week', label: t.week, align: 'right' },
                { key: 'signals', label: t.signals },
                { key: 'status', label: t.status },
                { key: 'actions', label: t.actions, align: 'right' },
            ]}
            rows={sources.map((source) => ({
                source: <SourceName source={source} />,
                type: <Chip>{kindLabel(source.kind)}</Chip>,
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

function Catalogue({ sources }: { sources: SourceRow[] }) {
    const t = useTexts(texts);
    const { kindLabel, readersText, signalText } = useSourceTexts();

    return (
        <DataTable
            minWidth={760}
            columns={[
                { key: 'source', label: t.source, width: 30 },
                { key: 'type', label: t.type },
                { key: 'week', label: t.week, align: 'right' },
                { key: 'signals', label: t.signals },
                { key: 'readers', label: t.readers },
                { key: 'actions', label: t.actions, align: 'right' },
            ]}
            rows={sources.map((source) => ({
                source: <SourceName source={source} />,
                type: <Chip>{kindLabel(source.kind)}</Chip>,
                week: source.storiesPerWeek,
                signals: signalText(source.signals),
                readers: readersText(source),
                actions: source.subscribed ? (
                    <span className="meta ng-muted">{t.inYours}</span>
                ) : (
                    <Button size="sm" icon="plus" onClick={() => subscribe(source)}>
                        {t.add}
                    </Button>
                ),
            }))}
        />
    );
}

export default function Index({ tab, q, count, storiesThisWeek, sources, popular }: Props) {
    const t = useTexts(texts);
    const { kindLabel, readersText } = useSourceTexts();
    const [search, setSearch] = useState(q);

    function submitSearch(event: FormEvent) {
        event.preventDefault();
        router.get('/sources', { tab, q: search || undefined }, { preserveState: true, replace: true });
    }

    function switchTab(next: string) {
        setSearch('');
        router.get('/sources', next === 'mine' ? {} : { tab: next });
    }

    const empty = tab === 'mine' ? (q ? t.noMatchMine : t.noneYet) : t.noMatch;

    return (
        <UserShell title={t.title} area="sources">
            <PageHeader
                title={t.title}
                subtitle={t.subtitle(count, storiesThisWeek)}
                actions={
                    <>
                        <form onSubmit={submitSearch} role="search">
                            <TextField
                                label={tab === 'mine' ? t.searchMine : t.searchCatalogue}
                                hideLabel
                                type="search"
                                placeholder={tab === 'mine' ? t.searchMine : t.searchCatalogue}
                                value={search}
                                onChange={(event) => setSearch(event.target.value)}
                            />
                        </form>
                        <Button variant="primary" icon="plus" href="/sources/add">
                            {t.addSource}
                        </Button>
                    </>
                }
            />
            <div>
                <SegmentedControl
                    label={t.which}
                    value={tab}
                    onChange={switchTab}
                    options={[
                        { value: 'mine', label: t.mine(count) },
                        { value: 'catalogue', label: t.catalogue },
                    ]}
                />
            </div>
            <Card padding="none">
                {sources.length === 0 ? (
                    <p className="body app-empty">{empty}</p>
                ) : tab === 'mine' ? (
                    <MySources sources={sources} />
                ) : (
                    <Catalogue sources={sources} />
                )}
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
                                        <Chip>{kindLabel(source.kind)}</Chip>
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
