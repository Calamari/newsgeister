import { Button, Card, DataTable, FunnelChart, PageHeader, SegmentedControl, StatTile } from '@ds';
import { router } from '@inertiajs/react';

import { CardHeading, Row } from '../../components/Layout';
import { PeriodBars } from '../../components/PeriodBars';
import type { PeriodBar } from '../../components/PeriodBars';
import { SignalComparison } from '../../components/SignalComparison';
import { UserShell } from '../../components/UserShell';
import { useFormat } from '../../lib/format';
import { useTexts } from '../../lib/i18n';

interface Totals {
    arrived: number;
    sources: number;
    shown: number;
    read: number;
    voted: number;
    liked: number;
    disliked: number;
    saved: number;
}

interface Signal {
    signal: 'facts' | 'hype' | 'ai';
    read: number;
    arrived: number;
    readN: number;
    arrivedN: number;
    available: boolean;
}

interface SourceRow {
    id: number;
    name: string;
    arrived: number;
    shown: number;
    read: number;
    liked: number;
    disliked: number;
}

interface Lesson {
    label: string;
    liked: number;
    disliked: number;
}

interface Props {
    period: '7d' | '30d' | 'all';
    /** The period's first and last day, YYYY-MM-DD (UTC). */
    from: string;
    to: string;
    totals: Totals;
    bars: PeriodBar[];
    barUnit: 'day' | 'week' | 'month';
    signals: Signal[];
    scored: number;
    readScored: number;
    sources: SourceRow[];
    taught: { more: Lesson[]; less: Lesson[]; rules: string[] };
}

const texts = {
    en: {
        periods: { '7d': '7 days', '30d': '30 days', all: 'All time' },
        source: 'Source',
        arrived: 'Arrived',
        shown: 'Shown',
        read: 'Read',
        liked: 'Liked',
        disliked: 'Disliked',
        saved: 'Saved',
        lesson: (label: string, liked: number, disliked: number) =>
            `${label}: you ${[liked > 0 ? `liked ${liked}` : '', disliked > 0 ? `disliked ${disliked}` : ''].filter(Boolean).join(', ')}`,
        title: 'Stats',
        sources: (n: number, formatted: string) => (n === 1 ? '1 source' : `${formatted} sources`),
        daysInUtc: 'days in UTC',
        period: 'Period',
        from: (sources: string) => `from ${sources}`,
        passed: (percent: string) => `${percent} passed your filter`,
        ofShown: (percent: string) => `${percent} of shown`,
        savedNow: 'saved now',
        savedPeriod: 'saved in this period, still saved',
        funnel: 'From arrival to vote',
        shownToYou: 'Shown to you',
        opened: 'Opened',
        voted: 'Voted',
        perUnit: {
            day: 'Arrived and read per day',
            week: 'Arrived and read per week',
            month: 'Arrived and read per month',
        },
        signals: 'Signals of what you read and of all arrivals',
        noScored: 'No scored story that you read yet in this period.',
        averages: (scored: string, read: string) =>
            `Averages over the ${scored} scored stories that arrived and the ${read} of them you read. AI counts only where a language model gave it with enough confidence.`,
        taught: 'What your votes taught the filter',
        more: 'Showing you more',
        moreNone: 'Nothing yet: like stories to see more of what they are about.',
        less: 'Showing you less',
        lessNone: 'Nothing yet.',
        rules: 'Rules you made with the agent',
        rulesNone: 'None in this period.',
        labels: 'By the labels of the stories you voted on, from the language model labeller. Your taste also learns from the stories’ content, beyond labels.',
        review: 'Review with the agent',
        bySource: 'By source',
        total: 'Total',
        noArrivals: 'No story arrived from your sources in this period.',
        note: 'Each number counts the stories that arrived in the period, one per story even when several sources carry it: how many the stream showed you, you opened, and you liked or disliked (your latest vote). Only you see these.',
    },
    de: {
        periods: { '7d': '7 Tage', '30d': '30 Tage', all: 'Gesamt' },
        source: 'Quelle',
        arrived: 'Eingetroffen',
        shown: 'Gezeigt',
        read: 'Gelesen',
        liked: 'Gefällt mir',
        disliked: 'Gefällt mir nicht',
        saved: 'Gemerkt',
        lesson: (label: string, liked: number, disliked: number) =>
            `${label}: ${[liked > 0 ? `${liked}× gefällt dir` : '', disliked > 0 ? `${disliked}× gefällt dir nicht` : ''].filter(Boolean).join(', ')}`,
        title: 'Statistik',
        sources: (n: number, formatted: string) => (n === 1 ? '1 Quelle' : `${formatted} Quellen`),
        daysInUtc: 'Tage in UTC',
        period: 'Zeitraum',
        from: (sources: string) => `aus ${sources}`,
        passed: (percent: string) => `${percent} haben deinen Filter passiert`,
        ofShown: (percent: string) => `${percent} der gezeigten`,
        savedNow: 'jetzt gemerkt',
        savedPeriod: 'in diesem Zeitraum gemerkt, noch gemerkt',
        funnel: 'Vom Eintreffen bis zur Bewertung',
        shownToYou: 'Dir gezeigt',
        opened: 'Geöffnet',
        voted: 'Bewertet',
        perUnit: {
            day: 'Eingetroffen und gelesen pro Tag',
            week: 'Eingetroffen und gelesen pro Woche',
            month: 'Eingetroffen und gelesen pro Monat',
        },
        signals: 'Signale dessen, was du liest, und aller eingetroffenen Artikel',
        noScored: 'In diesem Zeitraum hast du noch keinen bewerteten Artikel gelesen.',
        averages: (scored: string, read: string) =>
            `Durchschnitte über die ${scored} bewerteten Artikel, die eingetroffen sind, und die ${read} davon, die du gelesen hast. KI zählt nur, wo ein Sprachmodell den Wert mit genug Sicherheit angegeben hat.`,
        taught: 'Was deine Bewertungen dem Filter beigebracht haben',
        more: 'Davon zeigen wir dir mehr',
        moreNone: 'Noch nichts: Markiere Artikel mit „Gefällt mir“, um mehr von ihren Themen zu sehen.',
        less: 'Davon zeigen wir dir weniger',
        lessNone: 'Noch nichts.',
        rules: 'Regeln, die du mit dem Agenten erstellt hast',
        rulesNone: 'Keine in diesem Zeitraum.',
        labels: 'Nach den Labels der Artikel, die du bewertet hast, vom Sprachmodell vergeben. Dein Geschmack lernt auch aus dem Inhalt der Artikel, über die Labels hinaus.',
        review: 'Mit dem Agenten durchgehen',
        bySource: 'Nach Quelle',
        total: 'Gesamt',
        noArrivals: 'In diesem Zeitraum ist aus deinen Quellen kein Artikel eingetroffen.',
        note: 'Jede Zahl zählt die Artikel, die im Zeitraum eingetroffen sind, einmal pro Artikel, auch wenn mehrere Quellen ihn bringen: wie viele dir der Stream gezeigt hat, die du geöffnet hast und die dir gefallen oder nicht gefallen haben (deine letzte Bewertung). Nur du siehst diese Zahlen.',
    },
};

export default function Index({
    period,
    from,
    to,
    totals,
    bars,
    barUnit,
    signals,
    scored,
    readScored,
    sources,
    taught,
}: Props) {
    const t = useTexts(texts);
    const format = useFormat();
    const n = format.number;
    const percent = (part: number, whole: number) => format.percent(whole > 0 ? part / whole : 0);
    const day = (iso: string, withYear: boolean) =>
        format.date(`${iso}T00:00:00Z`, {
            day: 'numeric',
            month: 'long',
            year: withYear ? 'numeric' : undefined,
            timeZone: 'UTC',
        });
    const lessonLine = (l: Lesson) => t.lesson(l.label, l.liked, l.disliked);
    const sourceCount = t.sources(totals.sources, n(totals.sources));
    const periods = (['7d', '30d', 'all'] as const).map((value) => ({
        value,
        label: t.periods[value],
    }));
    const columns = [
        { key: 'name', label: t.source, width: 34 },
        { key: 'arrived', label: t.arrived, align: 'right' as const },
        { key: 'shown', label: t.shown, align: 'right' as const },
        { key: 'read', label: t.read, align: 'right' as const },
        { key: 'liked', label: t.liked, align: 'right' as const },
        { key: 'disliked', label: t.disliked, align: 'right' as const },
    ];
    const range = from === to ? day(to, true) : `${day(from, from.slice(0, 4) !== to.slice(0, 4))} – ${day(to, true)}`;
    const total = sources.reduce(
        (sum, s) => ({
            arrived: sum.arrived + s.arrived,
            shown: sum.shown + s.shown,
            read: sum.read + s.read,
            liked: sum.liked + s.liked,
            disliked: sum.disliked + s.disliked,
        }),
        { arrived: 0, shown: 0, read: 0, liked: 0, disliked: 0 },
    );
    const compared = signals.filter((s) => s.available);

    return (
        <UserShell title={t.title} area="stats">
            <PageHeader
                title={t.title}
                subtitle={`${range} · ${sourceCount} · ${t.daysInUtc}`}
                actions={
                    <SegmentedControl
                        label={t.period}
                        options={periods}
                        value={period}
                        onChange={(value) =>
                            router.get('/stats', value === '7d' ? {} : { period: value }, {
                                preserveScroll: true,
                            })
                        }
                    />
                }
            />
            <Row>
                <StatTile label={t.arrived} value={n(totals.arrived)} note={t.from(sourceCount)} />
                <StatTile
                    label={t.shown}
                    value={n(totals.shown)}
                    note={t.passed(percent(totals.shown, totals.arrived))}
                />
                <StatTile label={t.read} value={n(totals.read)} note={t.ofShown(percent(totals.read, totals.shown))} />
                <StatTile label={t.liked} value={n(totals.liked)} />
                <StatTile label={t.disliked} value={n(totals.disliked)} />
                <StatTile
                    label={t.saved}
                    value={n(totals.saved)}
                    note={period === 'all' ? t.savedNow : t.savedPeriod}
                />
            </Row>
            <div className="app-columns">
                <Card>
                    <CardHeading>{t.funnel}</CardHeading>
                    <FunnelChart
                        steps={[
                            { label: t.arrived, value: totals.arrived },
                            { label: t.shownToYou, value: totals.shown },
                            { label: t.opened, value: totals.read },
                            { label: t.voted, value: totals.voted },
                        ]}
                    />
                </Card>
                <Card>
                    <CardHeading>{t.perUnit[barUnit]}</CardHeading>
                    <PeriodBars bars={bars} unit={barUnit} />
                </Card>
            </div>
            <div className="app-columns">
                <Card>
                    <CardHeading>{t.signals}</CardHeading>
                    <div className="app-stack">
                        {compared.length > 0 ? (
                            <SignalComparison
                                rows={compared.map((s) => ({
                                    signal: s.signal,
                                    value: s.read,
                                    reference: s.arrived,
                                }))}
                            />
                        ) : (
                            <p className="body ng-soft">{t.noScored}</p>
                        )}
                        <p className="meta ng-muted">{t.averages(n(scored), n(readScored))}</p>
                    </div>
                </Card>
                <Card>
                    <CardHeading>{t.taught}</CardHeading>
                    <div className="app-stack app-stack--tight">
                        <div>
                            <p className="body-strong">{t.more}</p>
                            {taught.more.length > 0 ? (
                                <ul className="app-lessons">
                                    {taught.more.map((l) => (
                                        <li key={l.label} className="body ng-soft">
                                            {lessonLine(l)}
                                        </li>
                                    ))}
                                </ul>
                            ) : (
                                <p className="body ng-soft">{t.moreNone}</p>
                            )}
                        </div>
                        <div>
                            <p className="body-strong">{t.less}</p>
                            {taught.less.length > 0 ? (
                                <ul className="app-lessons">
                                    {taught.less.map((l) => (
                                        <li key={l.label} className="body ng-soft">
                                            {lessonLine(l)}
                                        </li>
                                    ))}
                                </ul>
                            ) : (
                                <p className="body ng-soft">{t.lessNone}</p>
                            )}
                        </div>
                        <div>
                            <p className="body-strong">{t.rules}</p>
                            <p className="body ng-soft">
                                {taught.rules.length > 0 ? taught.rules.join(' · ') : t.rulesNone}
                            </p>
                        </div>
                        <p className="meta ng-muted">{t.labels}</p>
                        <div>
                            <Button icon="agent" href="/agent">
                                {t.review}
                            </Button>
                        </div>
                    </div>
                </Card>
            </div>
            <Card>
                <CardHeading>{t.bySource}</CardHeading>
                {sources.length > 0 ? (
                    <DataTable
                        columns={columns}
                        rows={sources.map((s) => ({
                            ...s,
                            arrived: n(s.arrived),
                            shown: n(s.shown),
                            read: n(s.read),
                            liked: n(s.liked),
                            disliked: n(s.disliked),
                        }))}
                        footer={{
                            name: t.total,
                            arrived: n(total.arrived),
                            shown: n(total.shown),
                            read: n(total.read),
                            liked: n(total.liked),
                            disliked: n(total.disliked),
                        }}
                        minWidth={560}
                    />
                ) : (
                    <p className="body ng-soft">{t.noArrivals}</p>
                )}
            </Card>
            <p className="meta ng-muted">{t.note}</p>
        </UserShell>
    );
}
