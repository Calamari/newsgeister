import { Button, Card, Chip, DataTable, IconButton, PageHeader, SegmentedControl, TextField } from '@ds';
import { router } from '@inertiajs/react';
import { useState } from 'react';
import type { FormEvent } from 'react';

import { CardHeading, Lines, Row } from '../../components/Layout';
import { HealthStatus } from '../../components/SourceStatus';
import { StorySignals, kindLabel, readersText, signalText } from '../../components/StorySignals';
import { UserShell } from '../../components/UserShell';
import type { SourceRow } from '../../types/sources';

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
    if (source.paused) {
        return <Chip>Paused by you</Chip>;
    }

    return <HealthStatus value={source.health} />;
}

function MySources({ sources }: { sources: SourceRow[] }) {
    return (
        <DataTable
            minWidth={760}
            columns={[
                { key: 'source', label: 'Source', width: 30 },
                { key: 'type', label: 'Type' },
                { key: 'week', label: 'Stories a week', align: 'right' },
                { key: 'signals', label: 'Average signals' },
                { key: 'status', label: 'Status' },
                { key: 'actions', label: 'Actions', align: 'right' },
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
                            label={source.paused ? `Resume ${source.title}` : `Pause ${source.title}`}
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
                            label={`Remove ${source.title}`}
                            onClick={() => router.delete(`/subscriptions/${source.id}`, { preserveScroll: true })}
                        />
                    </div>
                ),
            }))}
        />
    );
}

function Catalogue({ sources }: { sources: SourceRow[] }) {
    return (
        <DataTable
            minWidth={760}
            columns={[
                { key: 'source', label: 'Source', width: 30 },
                { key: 'type', label: 'Type' },
                { key: 'week', label: 'Stories a week', align: 'right' },
                { key: 'signals', label: 'Average signals' },
                { key: 'readers', label: 'Readers' },
                { key: 'actions', label: 'Actions', align: 'right' },
            ]}
            rows={sources.map((source) => ({
                source: <SourceName source={source} />,
                type: <Chip>{kindLabel(source.kind)}</Chip>,
                week: source.storiesPerWeek,
                signals: signalText(source.signals),
                readers: readersText(source),
                actions: source.subscribed ? (
                    <span className="meta ng-muted">In your sources</span>
                ) : (
                    <Button size="sm" icon="plus" onClick={() => subscribe(source)}>
                        Add
                    </Button>
                ),
            }))}
        />
    );
}

export default function Index({ tab, q, count, storiesThisWeek, sources, popular }: Props) {
    const [search, setSearch] = useState(q);

    function submitSearch(event: FormEvent) {
        event.preventDefault();
        router.get('/sources', { tab, q: search || undefined }, { preserveState: true, replace: true });
    }

    function switchTab(next: string) {
        setSearch('');
        router.get('/sources', next === 'mine' ? {} : { tab: next });
    }

    const empty =
        tab === 'mine'
            ? q
                ? 'None of your sources matches the search.'
                : 'You have no sources yet. Add one, or pick from the catalogue.'
            : 'No source in the catalogue matches the search.';

    return (
        <UserShell title="Sources" area="sources">
            <PageHeader
                title="Sources"
                subtitle={`${count} ${count === 1 ? 'source' : 'sources'} · ${storiesThisWeek} stories in the last 7 days`}
                actions={
                    <>
                        <form onSubmit={submitSearch} role="search">
                            <TextField
                                label={tab === 'mine' ? 'Search your sources' : 'Search the catalogue'}
                                hideLabel
                                type="search"
                                placeholder={tab === 'mine' ? 'Search your sources' : 'Search the catalogue'}
                                value={search}
                                onChange={(event) => setSearch(event.target.value)}
                            />
                        </form>
                        <Button variant="primary" icon="plus" href="/sources/add">
                            Add a source
                        </Button>
                    </>
                }
            />
            <div>
                <SegmentedControl
                    label="Which sources"
                    value={tab}
                    onChange={switchTab}
                    options={[
                        { value: 'mine', label: `My sources · ${count}` },
                        { value: 'catalogue', label: 'Catalogue' },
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
            <div>
                <h2 className="title-section app-cardhead app-flush">Popular in the catalogue</h2>
                <p className="meta ng-muted">Signals are averages over each source&apos;s last 20 stories.</p>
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
                                {readersText(source)} · {source.storiesPerWeek} stories a week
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
                                Add
                            </Button>
                        </div>
                    </Card>
                ))}
                <Card className="app-dashed">
                    <div className="app-stack app-stack--tight">
                        <CardHeading as="h3">Something else?</CardHeading>
                        <p className="body ng-soft">
                            Paste any feed or page address, or browse the catalogue of sources that are already being
                            read here.
                        </p>
                        <div>
                            <Button variant="primary" icon="plus" href="/sources/add">
                                Add a source
                            </Button>
                        </div>
                    </div>
                </Card>
            </Row>
        </UserShell>
    );
}
