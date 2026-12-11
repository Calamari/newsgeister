import {
    Button,
    Card,
    DailyBars,
    DataTable,
    FunnelChart,
    PageHeader,
    SegmentedControl,
    SignalCompare,
    StatTile,
} from '@ds';
import { router } from '@inertiajs/react';

import { CardHeading, Row } from '../../components/Layout';
import { PeriodBars } from '../../components/PeriodBars';
import type { PeriodBar } from '../../components/PeriodBars';
import { UserShell } from '../../components/UserShell';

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

const periods = [
    { value: '7d', label: '7 days' },
    { value: '30d', label: '30 days' },
    { value: 'all', label: 'All time' },
];

const columns = [
    { key: 'name', label: 'Source', width: 34 },
    { key: 'arrived', label: 'Arrived', align: 'right' as const },
    { key: 'shown', label: 'Shown', align: 'right' as const },
    { key: 'read', label: 'Read', align: 'right' as const },
    { key: 'liked', label: 'Liked', align: 'right' as const },
    { key: 'disliked', label: 'Disliked', align: 'right' as const },
];

const percent = (part: number, whole: number) => (whole > 0 ? `${Math.round((part / whole) * 100)}%` : '0%');
const n = (value: number) => value.toLocaleString('en');

function day(iso: string, withYear: boolean): string {
    return new Date(`${iso}T00:00:00Z`).toLocaleDateString('en-GB', {
        day: 'numeric',
        month: 'long',
        year: withYear ? 'numeric' : undefined,
        timeZone: 'UTC',
    });
}

function lessonLine(l: Lesson): string {
    const parts = [l.liked > 0 ? `liked ${l.liked}` : '', l.disliked > 0 ? `disliked ${l.disliked}` : ''].filter(
        Boolean,
    );

    return `${l.label}: you ${parts.join(', ')}`;
}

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
        <UserShell title="Stats" area="stats">
            <PageHeader
                title="Stats"
                subtitle={`${range} · ${totals.sources === 1 ? '1 source' : `${n(totals.sources)} sources`} · days in UTC`}
                actions={
                    <SegmentedControl
                        label="Period"
                        options={periods}
                        value={period}
                        onChange={(value) =>
                            router.get('/stats', value === '7d' ? {} : { period: value }, { preserveScroll: true })
                        }
                    />
                }
            />
            <Row>
                <StatTile
                    label="Arrived"
                    value={n(totals.arrived)}
                    note={`from ${totals.sources === 1 ? '1 source' : `${n(totals.sources)} sources`}`}
                />
                <StatTile
                    label="Shown"
                    value={n(totals.shown)}
                    note={`${percent(totals.shown, totals.arrived)} passed your filter`}
                />
                <StatTile label="Read" value={n(totals.read)} note={`${percent(totals.read, totals.shown)} of shown`} />
                <StatTile label="Liked" value={n(totals.liked)} />
                <StatTile label="Disliked" value={n(totals.disliked)} />
                <StatTile
                    label="Saved"
                    value={n(totals.saved)}
                    note={period === 'all' ? 'saved now' : 'saved in this period, still saved'}
                />
            </Row>
            <div className="app-columns">
                <Card>
                    <CardHeading>From arrival to vote</CardHeading>
                    <FunnelChart
                        steps={[
                            { label: 'Arrived', value: totals.arrived },
                            { label: 'Shown to you', value: totals.shown },
                            { label: 'Opened', value: totals.read },
                            { label: 'Voted', value: totals.voted },
                        ]}
                    />
                </Card>
                <Card>
                    <CardHeading>
                        {barUnit === 'day' ? 'Arrived and read per day' : `Arrived and read per ${barUnit}`}
                    </CardHeading>
                    {barUnit === 'day' ? (
                        <DailyBars
                            days={bars.map((b) => ({
                                label: new Date(`${b.start}T00:00:00Z`).toLocaleDateString('en-GB', {
                                    weekday: 'short',
                                    timeZone: 'UTC',
                                }),
                                total: b.arrived,
                                part: b.read,
                            }))}
                        />
                    ) : (
                        <PeriodBars bars={bars} unit={barUnit} />
                    )}
                </Card>
            </div>
            <div className="app-columns">
                <Card>
                    <CardHeading>Signals of what you read and of all arrivals</CardHeading>
                    <div className="app-stack">
                        {compared.length > 0 ? (
                            <SignalCompare
                                rows={compared.map((s) => ({ signal: s.signal, value: s.read, reference: s.arrived }))}
                            />
                        ) : (
                            <p className="body ng-soft">No scored story that you read yet in this period.</p>
                        )}
                        <p className="meta ng-muted">
                            Averages over the {n(scored)} scored stories that arrived and the {n(readScored)} of them
                            you read. AI counts only where a language model gave it with enough confidence.
                        </p>
                    </div>
                </Card>
                <Card>
                    <CardHeading>What your votes taught the filter</CardHeading>
                    <div className="app-stack app-stack--tight">
                        <div>
                            <p className="body-strong">Showing you more</p>
                            {taught.more.length > 0 ? (
                                <ul className="app-lessons">
                                    {taught.more.map((l) => (
                                        <li key={l.label} className="body ng-soft">
                                            {lessonLine(l)}
                                        </li>
                                    ))}
                                </ul>
                            ) : (
                                <p className="body ng-soft">
                                    Nothing yet: like stories to see more of what they are about.
                                </p>
                            )}
                        </div>
                        <div>
                            <p className="body-strong">Showing you less</p>
                            {taught.less.length > 0 ? (
                                <ul className="app-lessons">
                                    {taught.less.map((l) => (
                                        <li key={l.label} className="body ng-soft">
                                            {lessonLine(l)}
                                        </li>
                                    ))}
                                </ul>
                            ) : (
                                <p className="body ng-soft">Nothing yet.</p>
                            )}
                        </div>
                        <div>
                            <p className="body-strong">Rules you made with the agent</p>
                            <p className="body ng-soft">
                                {taught.rules.length > 0 ? taught.rules.join(' · ') : 'None in this period.'}
                            </p>
                        </div>
                        <p className="meta ng-muted">
                            By the labels of the stories you voted on, from the language model labeller. Your taste also
                            learns from the stories' content, beyond labels.
                        </p>
                        <div>
                            <Button icon="agent" href="/agent">
                                Review with the agent
                            </Button>
                        </div>
                    </div>
                </Card>
            </div>
            <Card>
                <CardHeading>By source</CardHeading>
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
                            name: 'Total',
                            arrived: n(total.arrived),
                            shown: n(total.shown),
                            read: n(total.read),
                            liked: n(total.liked),
                            disliked: n(total.disliked),
                        }}
                        minWidth={560}
                    />
                ) : (
                    <p className="body ng-soft">No story arrived from your sources in this period.</p>
                )}
            </Card>
            <p className="meta ng-muted">
                Each number counts the stories that arrived in the period, one per story even when several sources carry
                it: how many the stream showed you, you opened, and you liked or disliked (your latest vote). Only you
                see these.
            </p>
        </UserShell>
    );
}
