import { Button, Card, Chip, DataTable, PageHeader, TextField } from '@ds';
import { router } from '@inertiajs/react';
import { useState } from 'react';
import type { FormEvent } from 'react';

import { StorySignals, useSourceTexts } from '../../components/StorySignals';
import { UserShell } from '../../components/UserShell';
import { useTexts } from '../../lib/i18n';
import type { SourceRow } from '../../types/sources';

const texts = {
    en: {
        title: 'Catalogue',
        subtitle: 'These are the sources other users read. Our catalogue expands with every user.',
        search: 'Search the catalogue',
        name: 'Name',
        category: 'Category',
        week: 'Stories a week',
        signals: 'Average signals',
        add: 'Add',
        addLabel: (title: string) => `Add ${title}`,
        inYours: 'In your sources',
        noMatch: 'No source in the catalogue matches the search.',
        empty: 'The catalogue is empty so far.',
    },
    de: {
        title: 'Katalog',
        subtitle: 'Das sind die Quellen, die andere Nutzer lesen. Unser Katalog wächst mit jedem Nutzer.',
        search: 'Katalog durchsuchen',
        name: 'Name',
        category: 'Kategorie',
        week: 'Artikel pro Woche',
        signals: 'Durchschnittliche Signale',
        add: 'Hinzufügen',
        addLabel: (title: string) => `${title} hinzufügen`,
        inYours: 'In deinen Quellen',
        noMatch: 'Keine Quelle im Katalog passt zur Suche.',
        empty: 'Der Katalog ist noch leer.',
    },
};

interface Props {
    q: string;
    sources: SourceRow[];
}

function subscribe(source: SourceRow) {
    router.post('/subscriptions', { sourceId: source.id, mode: 'filter', topics: '' }, { preserveScroll: true });
}

export default function Catalogue({ q, sources }: Props) {
    const t = useTexts(texts);
    const { categoryLabel } = useSourceTexts();
    const [search, setSearch] = useState(q);

    function submitSearch(event: FormEvent) {
        event.preventDefault();
        router.get('/sources/catalogue', { q: search || undefined }, { preserveState: true, replace: true });
    }

    return (
        <UserShell title={t.title} area="sources">
            <PageHeader
                title={t.title}
                subtitle={t.subtitle}
                actions={
                    <form onSubmit={submitSearch} role="search">
                        <TextField
                            label={t.search}
                            hideLabel
                            type="search"
                            placeholder={t.search}
                            value={search}
                            onChange={(event) => setSearch(event.target.value)}
                        />
                    </form>
                }
            />
            <Card padding="none">
                {sources.length === 0 ? (
                    <p className="body app-empty">{q ? t.noMatch : t.empty}</p>
                ) : (
                    <DataTable
                        minWidth={720}
                        columns={[
                            { key: 'name', label: t.name, width: 30 },
                            { key: 'category', label: t.category },
                            { key: 'week', label: t.week, align: 'right' },
                            { key: 'signals', label: t.signals },
                            { key: 'add', label: '', align: 'right' },
                        ]}
                        rows={sources.map((source) => ({
                            name: <span className="body-strong">{source.title}</span>,
                            category: source.category ? (
                                <Chip>{categoryLabel(source.category)}</Chip>
                            ) : (
                                <span className="meta ng-muted">–</span>
                            ),
                            week: source.storiesPerWeek,
                            signals: (
                                <StorySignals
                                    signals={{
                                        facts: source.signals.facts,
                                        hype: source.signals.hype,
                                        ai: source.signals.ai,
                                        aiUnsure: false,
                                    }}
                                />
                            ),
                            add: source.subscribed ? (
                                <span className="meta ng-muted">{t.inYours}</span>
                            ) : (
                                <Button
                                    size="sm"
                                    icon="plus"
                                    aria-label={t.addLabel(source.title)}
                                    onClick={() => subscribe(source)}
                                >
                                    {t.add}
                                </Button>
                            ),
                        }))}
                    />
                )}
            </Card>
        </UserShell>
    );
}
