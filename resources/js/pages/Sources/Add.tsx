import { Button, Card, Chip, Icon, OptionCard, PageHeader, SelectField, TextField } from '@ds';
import { Form, Link, router, useForm, usePoll } from '@inertiajs/react';
import { useEffect, useMemo, useState } from 'react';
import type { FormEvent } from 'react';

import { CardHeading, Lines } from '../../components/Layout';
import { Notice } from '../../components/Notice';
import { StorySignals, useSourceTexts } from '../../components/StorySignals';
import { UserShell } from '../../components/UserShell';
import type { Signals, SourceRow, StreamLimits } from '../../types/sources';
import { TextInput } from '../../components/TextInput';
import { useTexts } from '../../lib/i18n';

const texts = {
    en: {
        noDates: 'Its stories carry no dates, so we can’t tell how many arrive.',
        fewerThanOne: 'Fewer than one story a week lately.',
        about: (n: number, many: boolean) =>
            `About ${n} stories a week${many ? ', so your filter will have work to do' : ''}.`,
        notScored: 'Stories that are not scored yet are shown in your stream and ranked by time.',
        allPass: (n: number, facts: number, ai: number) =>
            `${n === 1 ? 'It' : `All ${n}`} would pass your current filter (facts of at least ${facts}, AI up to ${ai}).`,
        hidden: (hidden: number, n: number, facts: number, ai: number) =>
            `${hidden} of ${n} would be hidden by your filter (facts of at least ${facts}, AI up to ${ai}).`,
        lower: (low: number, hype: number) => `${low} would rank lower because of hype above ${hype}.`,
        step: (n: number) => `Step ${n}`,
        foundOne: (title: string) => `We found ${title}`,
        foundMany: (n: number, name: string) => `We found ${n} ways to follow ${name}`,
        known: 'Already in the catalogue.',
        latest: 'Its latest stories',
        noStories: 'This feed has no stories right now.',
        scoring: 'Scoring…',
        howMuch: 'How much of it do you want?',
        showMe: 'Show me',
        everything: 'Everything that passes my filter',
        strong: 'Only strong matches',
        topics: 'Topics to watch for (optional)',
        topicsExample: 'for example harbour, city council',
        topicsHint: 'Separate topics with commas.',
        strongNote:
            'A strong match names one of your topics or is close to stories you liked. Until you have liked a few, “Only strong matches” shows just the stories with your topics.',
        addToMine: 'Add to my sources',
        cancel: 'Cancel',
        orPick: 'Or pick from the catalogue',
        othersRead: 'Sources other people already read here. They start delivering right away.',
        searchName: 'Search by name',
        nothingMatches: 'Nothing in the catalogue matches.',
        add: 'Add',
        title: 'Add a source',
        sources: 'Sources',
        subtitle:
            'Paste an address or pick one from the catalogue. We check what is there before anything lands in your stream.',
        address: 'Feed or page address',
        addressLabel: 'Address',
        addressHint: 'Works with RSS and Atom feeds, and with pages that link to one.',
        checkAgain: 'Check again',
        check: 'Check',
        looking: 'Looking at the address…',
        politely: 'We read the page politely, one request at a time, and look for its feeds.',
        tip: 'Tip',
        tipText: 'Most news sites link their feed in the page, so the address of the section you read is enough.',
    },
    de: {
        noDates: 'Die Artikel dieser Quelle haben kein Datum, deshalb können wir nicht sagen, wie viele eintreffen.',
        fewerThanOne: 'Zuletzt weniger als ein Artikel pro Woche.',
        about: (n: number, many: boolean) =>
            `Etwa ${n} Artikel pro Woche${many ? ', dein Filter hat also einiges zu tun' : ''}.`,
        notScored: 'Artikel, die noch nicht bewertet sind, erscheinen in deinem Stream, sortiert nach Zeit.',
        allPass: (n: number, facts: number, ai: number) =>
            `${n === 1 ? 'Er würde' : `Alle ${n} würden`} deinen aktuellen Filter passieren (Fakten mindestens ${facts}, KI höchstens ${ai}).`,
        hidden: (hidden: number, n: number, facts: number, ai: number) =>
            `${hidden} von ${n} würde dein Filter ausblenden (Fakten mindestens ${facts}, KI höchstens ${ai}).`,
        lower: (low: number, hype: number) => `${low} würden wegen Hype über ${hype} weiter unten landen.`,
        step: (n: number) => `Schritt ${n}`,
        foundOne: (title: string) => `Gefunden: ${title}`,
        foundMany: (n: number, name: string) => `Wir haben ${n} Wege gefunden, ${name} zu folgen`,
        known: 'Schon im Katalog.',
        latest: 'Die neuesten Artikel',
        noStories: 'Dieser Feed hat gerade keine Artikel.',
        scoring: 'Wird bewertet…',
        howMuch: 'Wie viel davon möchtest du?',
        showMe: 'Zeig mir',
        everything: 'Alles, was meinen Filter passiert',
        strong: 'Nur starke Treffer',
        topics: 'Themen, auf die ich achten möchte (freiwillig)',
        topicsExample: 'zum Beispiel Hafen, Stadtrat',
        topicsHint: 'Trenne Themen mit Kommas.',
        strongNote:
            'Ein starker Treffer nennt eines deiner Themen oder ähnelt Artikeln, die dir gefallen haben. Bis dir ein paar gefallen haben, zeigt „Nur starke Treffer“ nur die Artikel mit deinen Themen.',
        addToMine: 'Zu meinen Quellen hinzufügen',
        cancel: 'Abbrechen',
        orPick: 'Oder wähl aus dem Katalog',
        othersRead: 'Quellen, die andere hier schon lesen. Diese Quellen liefern sofort.',
        searchName: 'Nach Namen suchen',
        nothingMatches: 'Nichts im Katalog passt.',
        add: 'Hinzufügen',
        title: 'Quelle hinzufügen',
        sources: 'Quellen',
        subtitle:
            'Füge eine Adresse ein oder wähl eine aus dem Katalog. Wir prüfen, was dort ist, bevor etwas in deinem Stream landet.',
        address: 'Feed- oder Seitenadresse',
        addressLabel: 'Adresse',
        addressHint: 'Funktioniert mit RSS- und Atom-Feeds und mit Seiten, die auf einen verlinken.',
        checkAgain: 'Erneut prüfen',
        check: 'Prüfen',
        looking: 'Wir sehen uns die Adresse an…',
        politely: 'Wir lesen die Seite rücksichtsvoll, eine Anfrage nach der anderen, und suchen ihre Feeds.',
        tip: 'Tipp',
        tipText:
            'Die meisten Nachrichtenseiten verlinken ihren Feed auf der Seite, die Adresse der Rubrik, die du liest, reicht also.',
    },
};

type Texts = (typeof texts)['en'];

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

function volume(option: Option, t: Texts): string {
    if (option.storiesPerWeek === null) {
        return t.noDates;
    }
    if (option.storiesPerWeek === 0) {
        return t.fewerThanOne;
    }

    return t.about(option.storiesPerWeek, option.storiesPerWeek > 70);
}

/** What the person's limits would do to the previewed stories, in one sentence. */
function verdict(items: PreviewItem[], limits: StreamLimits, t: Texts): string {
    const scored = items.filter((item) => item.signals.facts !== null || item.signals.hype !== null);
    if (scored.length === 0) {
        return t.notScored;
    }
    const hidden = scored.filter(
        (item) =>
            (item.signals.facts !== null && item.signals.facts < limits.facts_min) ||
            (item.signals.ai !== null && !item.signals.aiUnsure && item.signals.ai > limits.ai_max),
    ).length;
    const low = scored.filter((item) => item.signals.hype !== null && item.signals.hype > limits.hype_max).length;
    const parts = [
        hidden === 0
            ? t.allPass(scored.length, limits.facts_min, limits.ai_max)
            : t.hidden(hidden, scored.length, limits.facts_min, limits.ai_max),
    ];
    if (low > 0) {
        parts.push(t.lower(low, limits.hype_max));
    }

    return parts.join(' ');
}

function Found({ discovery, preview, limits }: { discovery: Discovery; preview: PreviewItem[]; limits: StreamLimits }) {
    const t = useTexts(texts);
    const { kindLabel } = useSourceTexts();
    const [selected, setSelected] = useState(discovery.options[0]?.sourceId ?? 0);
    const option = discovery.options.find((o) => o.sourceId === selected) ?? discovery.options[0];
    const items = preview.filter((item) => item.sourceId === option.sourceId);
    const name = discovery.options.length === 1 ? option.title : option.title.split(/ [·|–-] /)[0];

    return (
        <>
            <Card>
                <p className="meta ng-muted">{t.step(2)}</p>
                <CardHeading>
                    {discovery.options.length === 1
                        ? t.foundOne(option.title)
                        : t.foundMany(discovery.options.length, name)}
                </CardHeading>
                <div className="app-stack app-stack--tight">
                    {discovery.options.map((o) => (
                        <OptionCard
                            key={o.sourceId}
                            name="source"
                            title={`${o.title} · ${kindLabel(o.kind)}`}
                            description={o.known ? `${t.known} ${volume(o, t)}` : volume(o, t)}
                            selected={o.sourceId === option.sourceId}
                            onSelect={() => setSelected(o.sourceId)}
                        />
                    ))}
                    <h3 className="title-section app-flush">{t.latest}</h3>
                    {items.length === 0 ? (
                        <p className="body ng-muted">{t.noStories}</p>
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
                                        {item.scoring && <span className="meta ng-muted">{t.scoring}</span>}
                                    </div>
                                </li>
                            ))}
                        </ul>
                    )}
                    <p className="meta ng-muted">{verdict(items, limits, t)}</p>
                </div>
            </Card>
            <Card>
                <p className="meta ng-muted">{t.step(3)}</p>
                <CardHeading>{t.howMuch}</CardHeading>
                <Form
                    action="/subscriptions"
                    method="post"
                    transform={(data) => ({ ...data, sourceId: option.sourceId })}
                >
                    {({ errors, processing }) => (
                        <div className="app-stack">
                            <div className="app-fields">
                                <SelectField
                                    label={t.showMe}
                                    name="mode"
                                    defaultValue="filter"
                                    options={[
                                        { value: 'filter', label: t.everything },
                                        { value: 'strong_only', label: t.strong },
                                    ]}
                                />
                                <TextInput
                                    label={t.topics}
                                    name="topics"
                                    placeholder={t.topicsExample}
                                    error={errors.topics ?? errors.sourceId}
                                    hint={t.topicsHint}
                                />
                            </div>
                            <p className="meta ng-muted">{t.strongNote}</p>
                            <div className="app-buttons">
                                <Button type="submit" variant="primary" icon="plus" disabled={processing}>
                                    {t.addToMine}
                                </Button>
                                <Button href="/sources">{t.cancel}</Button>
                            </div>
                        </div>
                    )}
                </Form>
            </Card>
        </>
    );
}

function CatalogueCard({ catalogue }: { catalogue: SourceRow[] }) {
    const t = useTexts(texts);
    const { kindLabel, readersText } = useSourceTexts();
    const [search, setSearch] = useState('');
    const shown = useMemo(() => {
        const q = search.trim().toLowerCase();

        return catalogue
            .filter((s) => q === '' || s.title.toLowerCase().includes(q) || s.url.toLowerCase().includes(q))
            .slice(0, 6);
    }, [catalogue, search]);

    return (
        <Card>
            <CardHeading>{t.orPick}</CardHeading>
            <div className="app-stack app-stack--tight">
                <p className="meta ng-muted">{t.othersRead}</p>
                <TextField
                    label={t.searchName}
                    hideLabel
                    type="search"
                    placeholder={t.searchName}
                    value={search}
                    onChange={(event) => setSearch(event.target.value)}
                />
                {shown.length === 0 ? (
                    <p className="meta ng-muted">{t.nothingMatches}</p>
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
                                    {t.add}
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
    const t = useTexts(texts);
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
        <UserShell title={t.title} area="sources">
            <div>
                <Link className="app-link app-back meta" href="/sources">
                    <Icon name="back" size={14} /> {t.sources}
                </Link>
            </div>
            <PageHeader title={t.title} subtitle={t.subtitle} />
            <div className="app-columns">
                <div className="app-stack app-columns__main">
                    <Card>
                        <p className="meta ng-muted">{t.step(1)}</p>
                        <CardHeading>{t.address}</CardHeading>
                        <form onSubmit={check} className="app-searchrow">
                            <TextInput
                                label={t.addressLabel}
                                hideLabel
                                name="url"
                                type="text"
                                inputMode="url"
                                placeholder="https://example.com/news"
                                value={address.data.url}
                                onChange={(event) => address.setData('url', event.target.value)}
                                required
                                error={address.errors.url}
                                hint={t.addressHint}
                            />
                            <Button type="submit" disabled={address.processing || address.data.url.trim() === ''}>
                                {discovery ? t.checkAgain : t.check}
                            </Button>
                        </form>
                    </Card>
                    {discovery?.status === 'pending' && (
                        <Card>
                            <p className="meta ng-muted">{t.step(2)}</p>
                            <CardHeading>{t.looking}</CardHeading>
                            <p className="body ng-muted">{t.politely}</p>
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
                    <Chip>{t.tip}</Chip> {t.tipText}
                </p>
            )}
        </UserShell>
    );
}
