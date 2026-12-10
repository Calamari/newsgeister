import { Button, Card, Chip, Icon, OptionCard, PageHeader, SelectField, TextField } from '@ds';
import { Form, Link, router, useForm, usePoll } from '@inertiajs/react';
import { useEffect, useMemo, useState } from 'react';
import type { FormEvent } from 'react';

import { CardHeading, Lines } from '../../components/Layout';
import { Notice } from '../../components/Notice';
import { StorySignals, kindLabel, readersText } from '../../components/StorySignals';
import { UserShell } from '../../components/UserShell';
import type { Signals, SourceRow, StreamLimits } from '../../types/sources';

interface Option {
    sourceId: number;
    url: string;
    title: string;
    kind: string;
    /** null when the feed's stories carry no dates. */
    storiesPerWeek: number | null;
    known: boolean;
}

interface Discovery {
    id: number;
    url: string;
    status: 'pending' | 'done' | 'failed';
    error: string;
    options: Option[];
}

interface PreviewItem {
    id: number;
    sourceId: number;
    title: string;
    excerpt: string;
    signals: Signals;
    scoring: boolean;
}

interface Props {
    discovery: Discovery | null;
    preview: PreviewItem[];
    catalogue: SourceRow[];
    limits: StreamLimits;
}

/** How long the page keeps asking for signals before it stops. */
const pollFor = 3 * 60 * 1000;

function volume(option: Option): string {
    if (option.storiesPerWeek === null) {
        return 'Its stories carry no dates, so we can’t tell how many arrive.';
    }
    if (option.storiesPerWeek === 0) {
        return 'Fewer than one story a week lately.';
    }
    const many = option.storiesPerWeek > 70 ? ', so your filter will have work to do' : '';

    return `About ${option.storiesPerWeek} stories a week${many}.`;
}

/** What the person's limits would do to the previewed stories, in one sentence. */
function verdict(items: PreviewItem[], limits: StreamLimits): string {
    const scored = items.filter((item) => item.signals.facts !== null || item.signals.hype !== null);
    if (scored.length === 0) {
        return 'Stories that are not scored yet are shown in your stream and ranked by time.';
    }
    const hidden = scored.filter(
        (item) =>
            (item.signals.facts !== null && item.signals.facts < limits.facts_min) ||
            (item.signals.ai !== null && !item.signals.aiUnsure && item.signals.ai > limits.ai_max),
    ).length;
    const low = scored.filter((item) => item.signals.hype !== null && item.signals.hype > limits.hype_max).length;
    const parts = [
        hidden === 0
            ? `${scored.length === 1 ? 'It' : `All ${scored.length}`} would pass your current filter (facts of at least ${limits.facts_min}, AI up to ${limits.ai_max}).`
            : `${hidden} of ${scored.length} would be hidden by your filter (facts of at least ${limits.facts_min}, AI up to ${limits.ai_max}).`,
    ];
    if (low > 0) {
        parts.push(`${low} would rank lower because of hype above ${limits.hype_max}.`);
    }

    return parts.join(' ');
}

function Found({ discovery, preview, limits }: { discovery: Discovery; preview: PreviewItem[]; limits: StreamLimits }) {
    const [selected, setSelected] = useState(discovery.options[0]?.sourceId ?? 0);
    const option = discovery.options.find((o) => o.sourceId === selected) ?? discovery.options[0];
    const items = preview.filter((item) => item.sourceId === option.sourceId);
    const name = discovery.options.length === 1 ? option.title : option.title.split(/ [·|–-] /)[0];

    return (
        <>
            <Card>
                <p className="meta ng-muted">Step 2</p>
                <CardHeading>
                    {discovery.options.length === 1
                        ? `We found ${option.title}`
                        : `We found ${discovery.options.length} ways to follow ${name}`}
                </CardHeading>
                <div className="app-stack app-stack--tight">
                    {discovery.options.map((o) => (
                        <OptionCard
                            key={o.sourceId}
                            name="source"
                            title={`${o.title} · ${kindLabel(o.kind)}`}
                            description={o.known ? `Already in the catalogue. ${volume(o)}` : volume(o)}
                            selected={o.sourceId === option.sourceId}
                            onSelect={() => setSelected(o.sourceId)}
                        />
                    ))}
                    <h3 className="title-section app-flush">Its latest stories</h3>
                    {items.length === 0 ? (
                        <p className="body ng-muted">This feed has no stories right now.</p>
                    ) : (
                        <ul className="app-previews">
                            {items.map((item) => (
                                <li key={item.id} className="app-preview">
                                    <Lines>
                                        <span className="body-strong">{item.title}</span>
                                        {item.excerpt && <span className="meta ng-muted">{item.excerpt}</span>}
                                    </Lines>
                                    <div className="app-preview__signals">
                                        <StorySignals signals={item.signals} />
                                        {item.scoring && <span className="meta ng-muted">Scoring…</span>}
                                    </div>
                                </li>
                            ))}
                        </ul>
                    )}
                    <p className="meta ng-muted">{verdict(items, limits)}</p>
                </div>
            </Card>
            <Card>
                <p className="meta ng-muted">Step 3</p>
                <CardHeading>How much of it do you want?</CardHeading>
                <Form
                    action="/subscriptions"
                    method="post"
                    transform={(data) => ({ ...data, sourceId: option.sourceId })}
                >
                    {({ errors, processing }) => (
                        <div className="app-stack">
                            <div className="app-fields">
                                <SelectField
                                    label="Show me"
                                    name="mode"
                                    defaultValue="filter"
                                    options={[
                                        { value: 'filter', label: 'Everything that passes my filter' },
                                        { value: 'strong_only', label: 'Only strong matches' },
                                    ]}
                                />
                                <TextField
                                    label="Topics to watch for (optional)"
                                    name="topics"
                                    placeholder="for example harbour, city council"
                                    hint={errors.topics ?? errors.sourceId ?? 'Separate topics with commas.'}
                                />
                            </div>
                            <p className="meta ng-muted">
                                A strong match names one of your topics or is close to stories you liked. Until you have
                                liked a few, "Only strong matches" shows just the stories with your topics.
                            </p>
                            <div className="app-buttons">
                                <Button type="submit" variant="primary" icon="plus" disabled={processing}>
                                    Add to my sources
                                </Button>
                                <Link className="ng-btn button ng-btn--secondary" href="/sources">
                                    Cancel
                                </Link>
                            </div>
                        </div>
                    )}
                </Form>
            </Card>
        </>
    );
}

function CatalogueCard({ catalogue }: { catalogue: SourceRow[] }) {
    const [search, setSearch] = useState('');
    const shown = useMemo(() => {
        const q = search.trim().toLowerCase();

        return catalogue
            .filter((s) => q === '' || s.title.toLowerCase().includes(q) || s.url.toLowerCase().includes(q))
            .slice(0, 6);
    }, [catalogue, search]);

    return (
        <Card>
            <CardHeading>Or pick from the catalogue</CardHeading>
            <div className="app-stack app-stack--tight">
                <p className="meta ng-muted">
                    Sources other people already read here. They start delivering right away.
                </p>
                <TextField
                    label="Search by name"
                    hideLabel
                    type="search"
                    placeholder="Search by name"
                    value={search}
                    onChange={(event) => setSearch(event.target.value)}
                />
                {shown.length === 0 ? (
                    <p className="meta ng-muted">Nothing in the catalogue matches.</p>
                ) : (
                    <ul className="app-picks">
                        {shown.map((source) => (
                            <li key={source.id} className="app-pick">
                                <Lines>
                                    <span className="body-strong">{source.title}</span>
                                    <span className="meta ng-muted">
                                        {kindLabel(source.kind)} · {readersText(source)}
                                    </span>
                                </Lines>
                                <Button
                                    size="sm"
                                    onClick={() =>
                                        router.post('/subscriptions', {
                                            sourceId: source.id,
                                            mode: 'filter',
                                            topics: '',
                                        })
                                    }
                                >
                                    Add
                                </Button>
                            </li>
                        ))}
                    </ul>
                )}
            </div>
        </Card>
    );
}

export default function Add({ discovery, preview, catalogue, limits }: Props) {
    const waiting = discovery?.status === 'pending' || preview.some((item) => item.scoring);
    const { start, stop } = usePoll(2000, { only: ['discovery', 'preview'] }, { autoStart: false });
    const address = useForm({ url: discovery?.url ?? '' });

    useEffect(() => {
        if (!waiting) {
            return;
        }
        start();
        const timer = window.setTimeout(stop, pollFor);

        return () => {
            window.clearTimeout(timer);
            stop();
        };
    }, [waiting, start, stop, discovery?.id]);

    function check(event: FormEvent) {
        event.preventDefault();
        address.post('/sources/discoveries');
    }

    return (
        <UserShell title="Add a source" area="sources">
            <div>
                <Link className="app-link app-back meta" href="/sources">
                    <Icon name="back" size={14} /> Sources
                </Link>
            </div>
            <PageHeader
                title="Add a source"
                subtitle="Paste an address or pick one from the catalogue. We check what is there before anything lands in your stream."
            />
            <div className="app-columns">
                <div className="app-stack app-columns__main">
                    <Card>
                        <p className="meta ng-muted">Step 1</p>
                        <CardHeading>Feed or page address</CardHeading>
                        <form onSubmit={check} className="app-searchrow">
                            <TextField
                                label="Address"
                                hideLabel
                                name="url"
                                type="text"
                                inputMode="url"
                                placeholder="https://example.com/news"
                                value={address.data.url}
                                onChange={(event) => address.setData('url', event.target.value)}
                                required
                                hint={
                                    address.errors.url ??
                                    'Works with RSS and Atom feeds, and with pages that link to one.'
                                }
                            />
                            <Button type="submit" disabled={address.processing || address.data.url.trim() === ''}>
                                {discovery ? 'Check again' : 'Check'}
                            </Button>
                        </form>
                    </Card>
                    {discovery?.status === 'pending' && (
                        <Card>
                            <p className="meta ng-muted">Step 2</p>
                            <CardHeading>Looking at the address…</CardHeading>
                            <p className="body ng-muted">
                                We read the page politely, one request at a time, and look for its feeds.
                            </p>
                        </Card>
                    )}
                    {discovery?.status === 'failed' && <Notice status="warn">{discovery.error}</Notice>}
                    {discovery?.status === 'done' && discovery.options.length > 0 && (
                        <Found key={discovery.id} discovery={discovery} preview={preview} limits={limits} />
                    )}
                </div>
                <CatalogueCard catalogue={catalogue} />
            </div>
            {!discovery && (
                <p className="meta ng-muted">
                    <Chip>Tip</Chip> Most news sites link their feed in the page, so the address of the section you read
                    is enough.
                </p>
            )}
        </UserShell>
    );
}
