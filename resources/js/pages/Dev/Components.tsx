import {
    AppShell,
    Avatar,
    Button,
    Card,
    ChatBubble,
    Checkbox,
    Chip,
    Comment,
    Composer,
    CoverArt,
    DailyBars,
    DataTable,
    FriendCard,
    FunnelChart,
    Icon,
    IconButton,
    Logo,
    Mosaic,
    OptionCard,
    PageHeader,
    ProposalOption,
    SegmentedControl,
    SelectField,
    SideNav,
    SignalBars,
    SignalCompare,
    Slider,
    StatTile,
    StatusBadge,
    StoryTile,
    TextField,
} from '@ds';
import type { IconName, SignalCompareRow, Story } from '@ds';
import type { BillingView } from '../../types/billing';
import { Head, useForm } from '@inertiajs/react';
import { useState } from 'react';
import type { ReactNode } from 'react';

import { AccountDeletion, DataExport } from '../../components/AccountData';
import { AdminShell } from '../../components/AdminShell';
import { AdminTile, AdminTiles } from '../../components/AdminTile';
import { AgentComposer, ProposalChoice } from '../../components/AgentChat';
import { BulkBar, RowCheck } from '../../components/BulkActions';
import { UpgradeChoice } from '../../components/Billing';
import { PlanBox } from '../../components/PlanBox';
import { ArticleText } from '../../components/ArticleText';
import { EmptyState } from '../../components/EmptyState';
import { ErrorState, OfflineState } from '../../components/ErrorState';
import { ConnectionNotice } from '../../components/ConnectionNotice';
import { FactList } from '../../components/FactList';
import { Footer, LanguageSwitch } from '../../components/Footer';
import { GuestShell } from '../../components/GuestShell';
import { HandleField } from '../../components/HandleField';
import { CloseButton } from '../../components/CloseButton';
import { Dialog } from '../../components/Dialog';
import { DigestFields, DigestOffer } from '../../components/Digest';
import type { DigestChoice } from '../../components/Digest';
import { FriendTile } from '../../components/FriendTile';
import { HandleAvatar } from '../../components/HandleAvatar';
import { HandleSearch } from '../../components/HandleSearch';
import { CardHeading, Lines, Row, Stack } from '../../components/Layout';
import { LinkedText } from '../../components/LinkedText';
import { PublicStoryBody, RecommendationCard } from '../../components/RecommendationCard';
import { RecommendDialog } from '../../components/RecommendDialog';
import { ReloadButton } from '../../components/ReloadButton';
import { ReportDialog } from '../../components/ReportDialog';
import { SignalComparison } from '../../components/SignalComparison';
import { TextArea } from '../../components/TextArea';
import { TextInput } from '../../components/TextInput';
import { Notice, NoticeBox } from '../../components/Notice';
import { PeriodBars } from '../../components/PeriodBars';
import { usePhoneNav } from '../../components/PhoneNav';
import { RubricFields } from '../../components/RubricFields';
import { RuleList } from '../../components/RuleList';
import { SignalsTable } from '../../components/SignalsTable';
import { SocialButtons } from '../../components/SocialButtons';
import { COVER_SIZES, StoryCover } from '../../components/StoryCover';
import { StorySignals } from '../../components/StorySignals';
import { StreamGrid, StreamList } from '../../components/StreamLayouts';
import { StreamStack } from '../../components/StreamStack';
import { StreamMosaic, StreamTile } from '../../components/StreamTile';
import { ExpanderStatus, HealthStatus, ItemStatus } from '../../components/SourceStatus';
import { CodeArea, CodeBlock, ScriptDiff } from '../../components/Code';
import { ExpanderSettingsFields, emptySettings } from '../../components/ExpanderSettings';
import { TermsConsent } from '../../components/TermsConsent';
import { TextLink } from '../../components/TextLink';
import { UserMenu } from '../../components/UserMenu';
import { TermsBanner, UserShell } from '../../components/UserShell';
import type { RubricForm, Signals } from '../../types/eval';
import type { PublicStory, RecommendationCard as Rec } from '../../types/social';
import type { StreamStory } from '../../types/stream';
import cover480 from './samples/cover-480.webp';
import cover960 from './samples/cover-960.webp';

/*
 * The component library at a glance: every design system component and every
 * component of our own in resources/js/components, with a few variants each.
 * Served at /dev/components while APP_ENV is local. Add each new component here.
 */

const sampleArticle = `Die Stadtwerke erhöhen den Strompreis zum 1. März um 4,2 Prozent, teilte das Unternehmen am Dienstag mit.

Ein Haushalt mit 2.500 Kilowattstunden im Jahr zahlt damit rund 3,80 Euro mehr im Monat.`;

const expectedSignals: Signals = {
    facts_density: 78,
    facts_sourcing: 55,
    hype: 5,
    ai_likelihood: 10,
    ai_disclosed: false,
    type: 'report',
    labels: ['economy', 'local'],
};

const scoredSignals: Signals = {
    ...expectedSignals,
    facts_density: 64,
    hype: 31,
    type: 'announcement',
    labels: ['economy'],
};

const sampleRubric: RubricForm = {
    scores: [
        {
            key: 'facts_density',
            label: 'Facts: density',
            levels: ['almost no concrete facts', 'dense with facts'],
        },
        {
            key: 'hype',
            label: 'Hype',
            levels: ['sober, neutral voice', 'a sales pitch'],
        },
    ],
    types: [
        { key: 'report', description: 'A news report.' },
        { key: 'opinion', description: 'An opinion piece.' },
    ],
    labels: [
        { key: 'economy', description: 'The article is about the economy.' },
        {
            key: 'local',
            description: 'The article is about a single city or region.',
        },
    ],
};

const icons: IconName[] = [
    'like',
    'dislike',
    'save',
    'agent',
    'plus',
    'check',
    'pause',
    'trash',
    'send',
    'back',
    'warn',
    'search',
    'stream',
    'sources',
    'friends',
    'stats',
    'settings',
    'lock',
    'shuffle',
    'open',
    'down',
];

const stories: Story[] = [
    {
        id: 's1',
        source: 'Stadtbote',
        time: '06:40',
        readTime: '4 min read',
        title: 'The city council votes for a night bus network',
        what: 'Six new night lines start in spring, paid for by a higher parking fee in the centre.',
        why: 'Your topic transit, and two friends read this source.',
        tags: ['Transit', 'City'],
        facts: 82,
        hype: 18,
        ai: 9,
        palette: 'dawn',
        sunX: 30,
        href: '#',
    },
    {
        id: 's2',
        source: 'Tech Weekly',
        time: '07:15',
        readTime: '6 min read',
        title: 'A new chip promises twice the battery life',
        what: 'The maker shows lab numbers; independent tests are not out yet.',
        why: 'High hype, so ranked low.',
        tags: ['Hardware'],
        facts: 41,
        hype: 77,
        ai: 22,
        palette: 'lilac',
        sunX: 70,
        href: '#',
    },
    {
        id: 's3',
        source: 'Klimareport',
        time: '08:02',
        readTime: '3 min read',
        title: 'Spring arrives eleven days earlier than in 1990',
        what: 'Long-term records from 300 stations show the shift across the country.',
        why: 'Your topic climate.',
        facts: 90,
        hype: 12,
        ai: 5,
        palette: 'mint',
        sunX: 55,
        href: '#',
    },
    {
        id: 's4',
        source: 'Hafenzeitung',
        time: '09:30',
        readTime: '2 min read',
        title: 'Ferry timetable changes for the summer',
        what: 'Two more crossings in the evening from June.',
        why: 'You read this source often.',
        facts: 75,
        hype: 10,
        ai: 14,
        palette: 'harbour',
        sunX: 20,
        href: '#',
    },
    {
        id: 's5',
        source: 'Kulturseite',
        time: '10:10',
        readTime: '5 min read',
        title: 'The old cinema reopens with a film festival',
        what: 'A week of restored classics, with talks after each screening.',
        why: 'A friend saved this.',
        facts: 68,
        hype: 30,
        ai: 8,
        palette: 'ember',
        sunX: 80,
        href: '#',
    },
    {
        id: 's6',
        source: 'Wirtschaft heute',
        time: '11:45',
        readTime: '7 min read',
        title: 'Rents rise more slowly than last year',
        what: 'The index grew by 3.1 percent, down from 5.4.',
        why: 'Your topic housing.',
        facts: 85,
        hype: 20,
        ai: 11,
        palette: 'mist',
        sunX: 45,
        href: '#',
    },
    {
        id: 's7',
        source: 'Sportblatt',
        time: '12:20',
        readTime: '3 min read',
        title: 'The local club signs a new coach',
        what: 'She coached the youth team for six years.',
        why: 'Your topic football.',
        facts: 72,
        hype: 35,
        ai: 6,
        palette: 'dawn',
        sunX: 60,
        href: '#',
    },
];

const streamStory = (id: number, title: string, more: Partial<StreamStory> = {}): StreamStory => ({
    id,
    source: 'Stadtbote',
    title,
    publishedAt: new Date(Date.now() - id * 3_600_000).toISOString(),
    readingMinutes: 4,
    image: '',
    imageSrcset: '',
    what: 'Six new night lines start as a one-year pilot in spring, running every thirty minutes until 3 a.m. on weekends.',
    whatKind: 'summary',
    type: 'news',
    labels: ['transit'],
    labelTitles: ['Transit'],
    signals: { facts: 82, hype: 14, ai: 6, aiUnsure: false },
    saved: false,
    vote: 0,
    language: 'en',
    whatLanguage: 'en',
    why: 'Your topic "transit".',
    read: false,
    ...more,
});

/** A picture as /img serves it: our WebP copy in the sizes we keep. */
const picture = { image: cover960, imageSrcset: `${cover480} 480w, ${cover960} 960w` };

const streamStories: StreamStory[] = [
    streamStory(1, 'City council approves night-bus pilot for the northern districts', picture),
    streamStory(2, 'What the new rental index means for tenants', {
        why: 'Close to stories you liked.',
        vote: 1,
    }),
    streamStory(3, 'How a small-town library became a repair café', {
        whatKind: 'excerpt',
        signals: { facts: null, hype: null, ai: null, aiUnsure: false },
    }),
    streamStory(4, 'December timetable brings earlier first trains', {
        ...picture,
        saved: true,
    }),
    streamStory(5, 'The "revolutionary" battery startup still has no test results', {
        signals: { facts: 41, hype: 86, ai: 18, aiUnsure: false },
        why: 'New from Volt Weekly. High hype, so ranked low.',
    }),
    streamStory(6, 'Ten productivity habits for your mornings', {
        signals: { facts: 52, hype: 64, ai: 60, aiUnsure: true },
    }),
    streamStory(7, 'Open-source database ships its replication rewrite', {
        vote: -1,
        why: 'From your source Commit Log.',
    }),
];

const digestTimes = Array.from(
    { length: 48 },
    (_, i) => `${String(Math.floor(i / 2)).padStart(2, '0')}:${i % 2 === 0 ? '00' : '30'}`,
);

function Group({ id, title, children }: { id: string; title: string; children: ReactNode }) {
    return (
        <section id={id} className="app-stack">
            <h2 className="title-page">{title}</h2>
            {children}
        </section>
    );
}

/** One component with its variants side by side, or one under the other with `column`. */
const sampleRules = [
    {
        id: 1,
        name: 'Turn down funding announcements',
        explanation: 'Strongly turn down stories labelled “Funding announcement”, from any source.',
        enabled: true,
        createdAt: '2026-12-02T09:00:00Z',
        status: 'checking the last 7 days: 120 of 900 stories',
        labelOff: false,
    },
    {
        id: 2,
        name: 'Hide hype above 70 from LifeLoop',
        explanation: 'Hide stories with hype above 70, from LifeLoop.',
        enabled: false,
        createdAt: '2026-11-28T09:00:00Z',
        status: '',
        labelOff: false,
    },
    {
        id: 3,
        name: 'Hide coin hype',
        explanation: 'Hide stories labelled “Coin hype”, from any source.',
        enabled: true,
        createdAt: '2026-11-30T09:00:00Z',
        status: 'label “Coin hype” turned off: matches nothing until it is back on',
        labelOff: true,
    },
];

/** The configured prices (BILLING_PRICE_MONTHLY, BILLING_PRICE_YEARLY), as samples. */
const samplePrices: BillingView['prices'] = {
    monthly: { amount: '4.00', currency: 'EUR', cents: 400 },
    yearly: { amount: '40.00', currency: 'EUR', cents: 4000 },
};
const sampleCaps = { free: 20, paid: 100 };

const sampleReceipts: BillingView['receipts'] = [
    {
        number: 'NG-000002',
        paidAt: '2026-12-11T09:00:00Z',
        amount: 'EUR 4.00',
        tax: '',
        rate: '',
        smallBusiness: true,
        country: 'DE',
        periodStart: '2026-12-11T09:00:00Z',
        periodEnd: '2027-01-11T09:00:00Z',
        chargedBack: false,
        refunded: false,
    },
    {
        number: 'NG-000001',
        paidAt: '2026-11-11T09:00:00Z',
        amount: 'EUR 4.00',
        tax: 'EUR 0.67',
        rate: '20 %',
        smallBusiness: false,
        country: 'AT',
        periodStart: '2026-11-11T09:00:00Z',
        periodEnd: '2026-12-11T09:00:00Z',
        chargedBack: true,
        refunded: false,
    },
];

function sampleBilling(
    sub: Partial<NonNullable<BillingView['subscription']>> | null,
    view: Partial<BillingView> = {},
): BillingView {
    return {
        enabled: true,
        prices: samplePrices,
        smallBusiness: true,
        pending: false,
        lastCheckout: '',
        canUpgrade: sub === null,
        receipts: sub === null ? [] : sampleReceipts,
        endedByBank: false,
        subscription:
            sub === null
                ? null
                : {
                      status: 'active',
                      live: true,
                      interval: 'monthly',
                      amount: samplePrices.monthly,
                      paidUntil: '2027-01-11T09:00:00Z',
                      nextPaymentDate: '2027-01-11T00:00:00Z',
                      cancelled: false,
                      canKeep: false,
                      pastDue: false,
                      graceEnds: null,
                      paymentMethod: 'Visa ••4242',
                      canSwitch: true,
                      canChangeMethod: true,
                      methodInvalid: false,
                      paidAhead: true,
                      ...sub,
                  },
        ...view,
    };
}

function ComposerSample() {
    const [text, setText] = useState('');

    return (
        <AgentComposer
            label="Message to your agent"
            value={text}
            onChange={setText}
            onSubmit={() => setText('')}
            placeholder="Ask for a rule…"
            quickReplies={['Less hype', 'More from Tech Weekly']}
        />
    );
}

function ProposalSample() {
    const [applied, setApplied] = useState(false);

    return (
        <ProposalChoice
            title="Lower the hype limit for Tech Weekly"
            description="Stories above hype 60 from this source stay out of your stream."
            effect="Would have hidden 4 of 31 stories this week."
            applied={applied}
            onApply={() => setApplied(!applied)}
        />
    );
}

function DigestSample() {
    const [choice, setChoice] = useState<DigestChoice>({
        enabled: true,
        time: '07:00',
        weekdaysOnly: false,
        stories: 7,
        timezone: 'Europe/Berlin',
    });
    return (
        <DigestFields
            value={choice}
            onChange={setChoice}
            times={digestTimes}
            next="tomorrow at 07:00"
            savedTimezone="Europe/Berlin"
        />
    );
}

function Sample({ name, column, children }: { name: string; column?: boolean; children: ReactNode }) {
    return (
        <Card>
            <CardHeading as="h3">{name}</CardHeading>
            <div className={column ? 'ng-preview ng-preview--col' : 'ng-preview'}>{children}</div>
        </Card>
    );
}

/** BulkBar over a table with RowChecks: the actions show once a row is picked. */
function BulkActionsSample() {
    const names = ['Harbour Daily', 'Volt Weekly', 'Commit Log'];
    const [picked, setPicked] = useState<string[]>(['Volt Weekly']);

    return (
        <Stack>
            <BulkBar
                selected={`${picked.length} selected`}
                all={picked.length === names.length}
                onAll={(on) => setPicked(on ? names : [])}
                any={picked.length > 0}
            >
                <Button size="sm">Retry 4 failed items</Button>
                <Button size="sm" variant="danger">
                    Delete
                </Button>
            </BulkBar>
            <Card padding="none">
                <DataTable
                    columns={[
                        { key: 'pick', label: '' },
                        { key: 'name', label: 'Source' },
                        { key: 'state', label: 'State' },
                    ]}
                    rowHeader="name"
                    rows={names.map((name, i) => ({
                        pick: (
                            <RowCheck
                                label={`Select ${name}`}
                                checked={picked.includes(name)}
                                onChange={(on) => setPicked(on ? [...picked, name] : picked.filter((n) => n !== name))}
                            />
                        ),
                        name,
                        state:
                            i === 1 ? (
                                <span className="app-inline">
                                    <ItemStatus value="failed" />
                                    <ReloadButton label="Run again" />
                                </span>
                            ) : (
                                <ItemStatus value="ready" />
                            ),
                    }))}
                />
            </Card>
        </Stack>
    );
}

/** PhoneNav: the burger shows below 720px only and opens the drawer; narrow the window to try it. */
function PhoneNavSample() {
    const phone = usePhoneNav();

    return (
        <Stack>
            <Row>
                {phone.button}
                <span className="meta ng-muted">The burger (below 720px)</span>
            </Row>
            {phone.panel({
                children: (
                    <SideNav
                        items={[
                            { key: 'stream', label: 'Stream', icon: 'stream', href: '#phone-nav' },
                            { key: 'sources', label: 'Sources', icon: 'sources', href: '#phone-nav' },
                        ]}
                        active="stream"
                    />
                ),
            })}
        </Stack>
    );
}

function LegalSamples() {
    return (
        <>
            <Sample name="PhoneNav (usePhoneNav)" column>
                <PhoneNavSample />
            </Sample>
            <Sample name="Footer and LanguageSwitch" column>
                <Footer />
                <LanguageSwitch />
            </Sample>
            <Sample name="TermsConsent" column>
                <TermsConsent />
                <TermsConsent error="Accept the terms to sign up." />
            </Sample>
            <Sample name="TermsBanner (UserShell)" column>
                <TermsBanner
                    update={{
                        version: '2027-01-01',
                        changes: 'Comments can now be reported by guests.',
                        blocking: false,
                    }}
                />
            </Sample>
            <Sample name="DataExport and AccountDeletion (AccountData)" column>
                <DataExport
                    view={{
                        status: 'ready',
                        createdAt: '2026-12-10T08:12:00Z',
                        expiresAt: '2026-12-17T08:12:00Z',
                        url: '#data',
                        nextAt: '2026-12-11T08:12:00Z',
                    }}
                />
                <AccountDeletion handle="mara" hasPassword />
                <AccountDeletion handle="mara" hasPassword={false} />
            </Sample>
            <Sample name="EmptyState (an empty stream, Saved or recommendations)" column>
                <EmptyState
                    title="Your stream is empty"
                    text="Add a few sources and their new stories show up here, best matches first."
                    actions={
                        <>
                            <Button variant="primary" icon="plus">
                                Add a source
                            </Button>
                            <Button>Browse the catalogue</Button>
                        </>
                    }
                />
                <EmptyState title="Nothing saved yet" text="Save a story with its bookmark button." scene="bookcase" />
            </Sample>
            <Sample name="ErrorState (the error pages)" column>
                {[403, 404, 419, 429, 500, 503, 418].map((status) => (
                    <ErrorState key={status} status={status} />
                ))}
            </Sample>
            <Sample name="OfflineState (the Offline page the service worker shows)" column>
                <OfflineState />
            </Sample>
            <Sample name="ConnectionNotice (every shell, while there is no connection)" column>
                <ConnectionNotice connected={false} />
            </Sample>
        </>
    );
}

function Forms() {
    const [segment, setSegment] = useState('7');
    const [address, setAddress] = useState('');
    const [order, setOrder] = useState('match');
    const [liked, setLiked] = useState(true);
    const [visibility, setVisibility] = useState('public');
    const [facts, setFacts] = useState(40);

    return (
        <>
            <Sample name="SegmentedControl">
                <SegmentedControl
                    label="Period"
                    value={segment}
                    onChange={setSegment}
                    options={[
                        { value: '7', label: '7 days' },
                        { value: '30', label: '30 days' },
                        { value: '90', label: '90 days' },
                    ]}
                />
            </Sample>
            <Sample name="TextField" column>
                <TextField
                    label="Address"
                    placeholder="https://"
                    value={address}
                    onChange={(event) => setAddress(event.target.value)}
                    hint="A feed or the front page of a site."
                />
                <TextField label="Search sources" hideLabel placeholder="Search" />
                <TextField label="Disabled" value="@mara" disabled readOnly />
            </Sample>
            <Sample name="SelectField">
                <SelectField
                    label="Order"
                    value={order}
                    onChange={(event) => setOrder(event.target.value)}
                    options={[
                        { value: 'match', label: 'Best match' },
                        { value: 'time', label: 'Newest first' },
                        { value: 'source', label: 'By source' },
                    ]}
                />
            </Sample>
            <Sample name="Checkbox" column>
                <Checkbox
                    label="Show friends which stories I liked"
                    checked={liked}
                    onChange={(event) => setLiked(event.target.checked)}
                />
                <Checkbox label="Hide stories about celebrities" description="Made on 3 May" defaultChecked />
            </Sample>
            <Sample name="OptionCard" column>
                <OptionCard
                    name="visibility"
                    title="Public feed"
                    description="Friends see what you read and like."
                    selected={visibility === 'public'}
                    onSelect={() => setVisibility('public')}
                />
                <OptionCard
                    name="visibility"
                    title="Private feed"
                    description="Nobody sees what you read."
                    selected={visibility === 'private'}
                    onSelect={() => setVisibility('private')}
                />
                <OptionCard name="visibility" title="Shared with a group" description="Pick who sees it." locked />
            </Sample>
            <Sample name="Slider" column>
                <Slider label="Facts at least" value={facts} onChange={setFacts} />
            </Sample>
        </>
    );
}

function Charts() {
    const [rows, setRows] = useState<SignalCompareRow[]>([
        { signal: 'facts', value: 74, reference: 58, preference: 40 },
        { signal: 'hype', value: 21, reference: 39, preference: 60 },
        { signal: 'ai', value: 12, reference: 18, preference: 50 },
    ]);

    return (
        <>
            <Sample name="StatTile" column>
                <Row>
                    <StatTile label="Stories arrived" value="1,284" />
                    <StatTile label="Shown to you" value="552" note="43% of arrived" />
                    <StatTile label="Opened" value="96" note="17% of shown" />
                </Row>
            </Sample>
            <Sample name="FunnelChart" column>
                <FunnelChart
                    steps={[
                        { label: 'Arrived', value: 1284 },
                        { label: 'Shown to you', value: 552 },
                        { label: 'Opened', value: 96 },
                        { label: 'Voted', value: 31 },
                    ]}
                />
            </Sample>
            <Sample name="DailyBars" column>
                <DailyBars
                    totalLabel="Arrived"
                    partLabel="Read"
                    days={['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'].map((label, i) => ({
                        label,
                        total: 160 + ((i * 37) % 90),
                        part: 10 + ((i * 13) % 25),
                    }))}
                />
            </Sample>
            <Sample name="SignalCompare" column>
                <SignalCompare
                    valueLabel="you read"
                    referenceLabel="all arrivals"
                    rows={rows.map((row) => ({ ...row, preference: undefined }))}
                />
                <SignalCompare
                    valueLabel="you read"
                    referenceLabel="all arrivals"
                    rows={rows}
                    onPreferenceChange={(signal, value) =>
                        setRows((current) =>
                            current.map((row) => (row.signal === signal ? { ...row, preference: value } : row)),
                        )
                    }
                />
            </Sample>
            <Sample name="DataTable" column>
                <DataTable
                    columns={[
                        { key: 'source', label: 'Source', width: 40 },
                        { key: 'stories', label: 'Stories', align: 'right' },
                        { key: 'read', label: 'Read', align: 'right' },
                        { key: 'status', label: 'Status' },
                    ]}
                    rows={[
                        {
                            source: 'Stadtbote',
                            stories: 212,
                            read: 31,
                            status: <StatusBadge status="ok">Healthy</StatusBadge>,
                        },
                        {
                            source: 'Tech Weekly',
                            stories: 96,
                            read: 4,
                            status: <StatusBadge status="warn">Failing</StatusBadge>,
                        },
                    ]}
                    footer={{ source: 'Total', stories: 308, read: 35, status: '' }}
                />
            </Sample>
        </>
    );
}

function Conversation() {
    const [message, setMessage] = useState('');
    const [applied, setApplied] = useState(false);

    return (
        <>
            <Sample name="ChatBubble" column>
                <div className="ng-chat">
                    <ChatBubble from="agent">You marked this story as too much hype. Shall I change a rule?</ChatBubble>
                    <ChatBubble from="user">Yes, for this source only.</ChatBubble>
                </div>
            </Sample>
            <Sample name="ProposalOption" column>
                <ProposalOption
                    title="Lower the hype limit for Tech Weekly"
                    description="Hide stories from Tech Weekly with hype above 60."
                    effect="Would have hidden 9 of 96 stories last week."
                    applied={applied}
                    onApply={() => setApplied(!applied)}
                />
                <ProposalOption title="Only this story" description="Hide this story." applied />
            </Sample>
            <Sample name="Composer" column>
                <Composer
                    label="Message to the agent"
                    value={message}
                    onChange={setMessage}
                    onSubmit={() => setMessage('')}
                    placeholder="Tell the agent what bothers you"
                    quickReplies={['Too much hype', 'Not my topic', 'Seen it before']}
                />
            </Sample>
            <Sample name="Comment" column>
                <Comment who="@mara" initial="M" tone="violet">
                    The second half is the interesting part.
                </Comment>
                <Comment who="@jonas" initial="J" tone="sun">
                    Agreed.
                </Comment>
            </Sample>
            <Sample name="FriendCard" column>
                <Row>
                    <FriendCard
                        handle="@mara"
                        initial="M"
                        tone="violet"
                        overlap="9 sources · 3 in common"
                        top="Stadtbote, Klimareport"
                        href="#"
                    />
                    <FriendCard
                        handle="@jonas"
                        initial="J"
                        tone="sun"
                        overlap="4 sources · 1 in common"
                        top="Sportblatt"
                    />
                </Row>
            </Sample>
        </>
    );
}

function StoriesGroup() {
    const [saved, setSaved] = useState(false);

    return (
        <>
            <Sample name="SignalBars">
                <SignalBars facts={82} hype={18} ai={9} />
                <SignalBars facts={41} hype={77} ai={22} />
            </Sample>
            <Sample name="CoverArt" column>
                <Row>
                    {(['dawn', 'mint', 'lilac', 'harbour', 'ember', 'mist'] as const).map((palette, i) => (
                        <Card key={palette} padding="none">
                            <CoverArt palette={palette} sunX={15 + i * 14} height="120px" />
                        </Card>
                    ))}
                </Row>
            </Sample>
            <Sample name="StoryTile" column>
                {(['feature', 'tall', 'side', 'small', 'text'] as const).map((variant, i) => (
                    <StoryTile
                        key={variant}
                        story={stories[i]}
                        variant={variant}
                        saved={variant === 'feature' && saved}
                        onSave={() => setSaved(!saved)}
                        agentHref="#"
                    />
                ))}
            </Sample>
            <Sample name="Mosaic (side tiles put their picture on top below 720px)" column>
                {([0, 1, 2] as const).map((layout) => (
                    <Mosaic key={layout} layout={layout} stories={stories} />
                ))}
            </Sample>
        </>
    );
}

const publicStory: PublicStory = {
    id: 9,
    title: 'How a small-town library became a repair café',
    source: 'Feldpost Magazin',
    url: 'https://example.org/library',
    publishedAt: '2026-12-10T08:12:00Z',
    signals: { facts: 71, hype: 15, ai: 3, aiUnsure: false },
};

const recommendation = (more: Partial<Rec>): Rec => ({
    id: 1,
    from: 'mara',
    note: 'Made me want to fix my toaster. Worth the 12 minutes: https://example.org/library',
    noteRemoved: false,
    public: true,
    at: '2026-12-10T08:12:00Z',
    unread: true,
    mine: false,
    story: null,
    item: publicStory,
    comments: [
        {
            id: 1,
            who: 'lea',
            body: 'Read it on the train this morning. Lovely.',
            removed: false,
            at: '2026-12-10T09:00:00Z',
            canDelete: false,
            canReport: true,
        },
        {
            id: 2,
            who: 'jonas',
            body: '',
            removed: true,
            at: '2026-12-10T09:30:00Z',
            canDelete: false,
            canReport: false,
        },
    ],
    canComment: true,
    canReport: true,
    ...more,
});

function SocialSamples() {
    const [dialog, setDialog] = useState(false);
    const [recommending, setRecommending] = useState<number | null>(null);
    const [reporting, setReporting] = useState<{
        recommendationId: number;
        commentId?: number;
    } | null>(null);

    return (
        <>
            <Sample name="HandleAvatar">
                <HandleAvatar handle="mara" />
                <HandleAvatar handle="jonas" />
                <HandleAvatar handle="lea" size="sm" />
            </Sample>
            <Sample name="UserMenu (UserShell's header; its Log out really logs you out)">
                <UserMenu handle="mara" />
            </Sample>
            <Sample name="LinkedText">
                <p className="body">
                    <LinkedText text={'A note with a link https://example.org/a and\na second line.'} />
                </p>
            </Sample>
            <Sample name="TextArea" column>
                <TextArea label="Note (optional)" hint="0 / 500" />
                <TextArea label="Your message" error="The message field must be at least 10 characters." />
            </Sample>
            <Sample name="TextInput" column>
                <TextInput label="Email" type="email" hint="We answer to this address." />
                <TextInput label="Email" type="email" error="The email field must be a valid email address." />
                <TextInput
                    label="Email, checked while typing"
                    type="email"
                    hint="Type something, leave the field, then fix it."
                    check={(value) => (value.includes('@') ? undefined : 'This doesn’t look like an email address.')}
                />
                <TextInput
                    label="Password"
                    type="password"
                    aside={
                        <span className="meta">
                            <TextLink href="/forgot-password">Forgot your password?</TextLink>
                        </span>
                    }
                />
            </Sample>
            <Sample name="FriendTile">
                <FriendTile
                    friend={{
                        id: 1,
                        handle: 'mara',
                        recommendations: 14,
                        latestTitle: publicStory.title,
                        latestAt: publicStory.publishedAt,
                    }}
                />
                <FriendTile
                    friend={{
                        id: 2,
                        handle: 'jonas',
                        recommendations: 0,
                        latestTitle: '',
                        latestAt: null,
                    }}
                />
            </Sample>
            <Sample name="HandleSearch (asks the server)" column>
                <HandleSearch />
            </Sample>
            <Sample name="PublicStoryBody" column>
                <Card padding="none">
                    <PublicStoryBody item={publicStory} />
                </Card>
            </Sample>
            <Sample name="RecommendationCard" column>
                <RecommendationCard rec={recommendation({})} context="inbox" onReport={setReporting} />
                <RecommendationCard
                    rec={recommendation({
                        id: 2,
                        story: streamStories[0],
                        item: null,
                        unread: false,
                        public: false,
                        comments: [],
                    })}
                    context="feed"
                    onRecommend={setRecommending}
                />
                <RecommendationCard
                    rec={recommendation({
                        id: 3,
                        comments: undefined,
                        canComment: false,
                        canReport: false,
                        unread: false,
                    })}
                    context="page"
                />
            </Sample>
            <Sample name="CloseButton">
                <CloseButton />
                <CloseButton label="Schließen" />
            </Sample>
            <Sample name="Dialog, RecommendDialog, ReportDialog">
                <Button onClick={() => setDialog(true)}>Open a dialog</Button>
                <Button onClick={() => setRecommending(streamStories[0].id)}>Recommend (asks the server)</Button>
                <Button onClick={() => setReporting({ recommendationId: 1 })}>Report (sends to the server)</Button>
                <Dialog open={dialog} title="A dialog" onClose={() => setDialog(false)}>
                    <p className="body">The browser's modal dialog, drawn as a card.</p>
                </Dialog>
                <RecommendDialog itemId={recommending} onClose={() => setRecommending(null)} />
                <ReportDialog target={reporting} onClose={() => setReporting(null)} />
            </Sample>
        </>
    );
}

export default function Components() {
    const [pressed, setPressed] = useState(true);
    const navItems = [
        { key: 'stream', label: 'Stream', icon: 'stream' as const, href: '#' },
        { key: 'sources', label: 'Sources', icon: 'sources' as const, href: '#' },
        { key: 'friends', label: 'Friends', icon: 'friends' as const, href: '#' },
        { key: 'stats', label: 'Stats', icon: 'stats' as const, href: '#' },
        { key: 'agent', label: 'Agent', icon: 'agent' as const, href: '#' },
        {
            key: 'settings',
            label: 'Settings',
            icon: 'settings' as const,
            href: '#',
        },
    ];

    return (
        <div className="ng-shell">
            <Head title="Components" />
            <div className="ng-shell__inner app-stack">
                <header className="ng-shell__header">
                    <Logo />
                    <div className="ng-shell__user table">
                        <span className="ng-shell__vis">Local only</span>
                    </div>
                </header>
                <PageHeader
                    title="Components"
                    subtitle="The design system components (core, product, charts, layout), then our own from resources/js/components."
                />

                <Group id="core" title="Core">
                    <Sample name="Logo">
                        <Logo />
                        <Logo size={40} />
                        <Logo wordmark={false} />
                    </Sample>
                    <Sample name="Button">
                        <Button>Cancel</Button>
                        <Button variant="primary">Save changes</Button>
                        <Button variant="danger" icon="trash">
                            Delete account
                        </Button>
                        <Button size="sm" icon="plus">
                            Add a source
                        </Button>
                        <Button pill>Not my topic</Button>
                        <Button href="#">A link as a button</Button>
                        <Button disabled>Disabled</Button>
                    </Sample>
                    <Sample name="IconButton">
                        <IconButton icon="save" label="Save" />
                        <IconButton
                            icon="like"
                            label="Like: more like this"
                            pressed={pressed}
                            onClick={() => setPressed(!pressed)}
                        />
                        <IconButton icon="search" label="Search" variant="outline" />
                        <IconButton icon="open" label="Open" href="#" />
                    </Sample>
                    <Forms />
                    <Sample name="Card" column>
                        <Row>
                            <Card>
                                <CardHeading as="h3">Padding md</CardHeading>
                                <p className="body ng-muted">The default.</p>
                            </Card>
                            <Card padding="sm">
                                <p className="body ng-muted">Padding sm</p>
                            </Card>
                        </Row>
                    </Sample>
                    <Sample name="Chip">
                        <Chip>Transit</Chip>
                        <Chip tone="accent">New</Chip>
                        <Chip tone="lock">Private plan</Chip>
                    </Sample>
                    <Sample name="Avatar">
                        {(['accent', 'violet', 'sun', 'ink'] as const).map((tone) => (
                            <Avatar key={tone} initial={tone[0].toUpperCase()} tone={tone} />
                        ))}
                        <Avatar initial="M" tone="violet" size="sm" />
                    </Sample>
                    <Sample name="StatusBadge">
                        <StatusBadge status="ok">Healthy</StatusBadge>
                        <StatusBadge status="warn">Failing</StatusBadge>
                        <StatusBadge status="agent">Agent rule</StatusBadge>
                    </Sample>
                    <Sample name="Icon">
                        {icons.map((name) => (
                            <span key={name} title={name}>
                                <Icon name={name} />
                            </span>
                        ))}
                    </Sample>
                </Group>

                <Group id="product" title="Product">
                    <StoriesGroup />
                    <Conversation />
                </Group>

                <Group id="charts" title="Charts">
                    <Charts />
                </Group>

                <Group id="layout" title="Layout">
                    <Sample name="PageHeader" column>
                        <PageHeader title="Sources" subtitle="6 sources · 212 stories in the last 7 days" />
                        <PageHeader
                            title="Stream"
                            subtitle="Sorted by match"
                            actions={<Button icon="shuffle">Shuffle</Button>}
                        />
                    </Sample>
                    <Sample name="SideNav">
                        <SideNav items={navItems} active="sources" footer="Private plan" />
                    </Sample>
                    <Sample name="AppShell" column>
                        <AppShell
                            handle="@mara"
                            visibility="Private feed"
                            nav={<SideNav items={navItems} active="stream" />}
                        >
                            <PageHeader
                                title="Stream"
                                subtitle="An AppShell inside this page, so it shows at full height."
                            />
                        </AppShell>
                    </Sample>
                </Group>

                <Group id="own" title="Our own components">
                    <Sample name="Stack and Row (Layout)" column>
                        <Stack>
                            <Row>
                                <StatTile label="Items" value="1,070" />
                                <StatTile label="Ready" value="988" />
                            </Row>
                            <Row>
                                <Card>
                                    <p className="body">A card in a row</p>
                                </Card>
                                <Card>
                                    <p className="body">Another card</p>
                                </Card>
                            </Row>
                        </Stack>
                    </Sample>
                    <Sample name="CardHeading (Layout)">
                        <Card>
                            <CardHeading>Latest items</CardHeading>
                            <p className="body ng-muted">Content under the heading.</p>
                        </Card>
                    </Sample>
                    <Sample name="Lines (Layout)">
                        <Lines>
                            <TextLink href="#">Süddeutsche Topthemen</TextLink>
                            <span className="meta ng-muted">https://rss.sueddeutsche.de/rss/Topthemen</span>
                        </Lines>
                    </Sample>
                    <Sample name="TextLink">
                        <TextLink href="/dev/components">Inside the app</TextLink>
                        <TextLink href="https://example.com" external>
                            Leaves the app
                        </TextLink>
                    </Sample>
                    <Sample name="FactList" column>
                        <FactList
                            facts={[
                                { label: 'Kind', value: 'RSS' },
                                { label: 'Language', value: 'de' },
                                { label: 'Interval', value: '45 min' },
                                { label: 'Health', value: <HealthStatus value="ok" /> },
                            ]}
                        />
                    </Sample>
                    <Sample name="DigestOffer (Digest)" column>
                        <DigestOffer times={digestTimes} onAnswer={() => undefined} />
                    </Sample>
                    <Sample name="DigestFields (Digest)" column>
                        <DigestSample />
                    </Sample>
                    <Sample name="Notice" column>
                        <Notice>Queued: the fetcher picks this source up in its next round.</Notice>
                        <Notice status="warn">Last error: HTTP 403 Forbidden</Notice>
                        <Notice link={{ href: '/settings#digest', label: 'Change it in Settings' }}>
                            The Digest is on, at 07:00 Europe/Berlin time.
                        </Notice>
                    </Sample>
                    <Sample name="NoticeBox" column>
                        <NoticeBox status="agent" title="Finishing your upgrade…">
                            Mollie tells us about your payment in a moment. This box changes by itself.
                        </NoticeBox>
                        <NoticeBox
                            status="warn"
                            title="Payment failed"
                            actions={<Button variant="primary">Update payment method</Button>}
                        >
                            Your last payment didn’t go through. You keep Paid for seven more days.
                        </NoticeBox>
                        <NoticeBox title="Nothing was charged">The payment was cancelled.</NoticeBox>
                    </Sample>
                    <Sample name="HealthStatus and ItemStatus (SourceStatus)">
                        <HealthStatus value="ok" />
                        <HealthStatus value="failing" />
                        <HealthStatus value="paused" />
                        <HealthStatus value="layout_changed" />
                        <ItemStatus value="discovered" />
                        <ItemStatus value="extracted" />
                        <ItemStatus value="ready" />
                        <ItemStatus value="failed" />
                        <ItemStatus value="duplicate" />
                        <ItemStatus value="skipped" />
                        <ItemStatus value="expanded" />
                        <ExpanderStatus value="ok" />
                        <ExpanderStatus value="failing" />
                        <ExpanderStatus value="empty" />
                    </Sample>
                    <Sample name="CodeArea, CodeBlock and ScriptDiff (Code)" column>
                        <CodeArea
                            label="Script"
                            hint="Starlark, a small dialect of Python."
                            rows={5}
                            defaultValue={sampleScript}
                        />
                        <CodeArea
                            label="Script"
                            error="expander script: line 2: undefined: kep"
                            rows={3}
                            defaultValue="def expand(page):\n    return [kep(page.url)]"
                        />
                        <CodeBlock label="Printed">{'3 sections\n12 links'}</CodeBlock>
                        <ScriptDiff
                            label="Changes"
                            before={sampleScript}
                            after={sampleScript.replace('article a', 'li.story a')}
                        />
                    </Sample>
                    <Sample name="ExpanderSettingsFields (ExpanderSettings)" column>
                        <ExpanderSettingsSample />
                    </Sample>
                    <Sample name="BulkBar and RowCheck (BulkActions), ReloadButton" column>
                        <BulkActionsSample />
                    </Sample>
                    <Sample name="ArticleText" column>
                        <Card>
                            <ArticleText text={sampleArticle} />
                        </Card>
                    </Sample>
                    <Sample name="SignalsTable" column>
                        <Card padding="none">
                            <SignalsTable
                                columns={[
                                    { label: 'Expected', signals: expectedSignals },
                                    {
                                        label: 'laya-multilingual',
                                        signals: scoredSignals,
                                        confidences: {
                                            facts_density: 0.81,
                                            hype: 0.44,
                                            type: 0.62,
                                        },
                                    },
                                    { label: 'llm-sonnet (shadow)', signals: null },
                                ]}
                            />
                        </Card>
                    </Sample>
                    <Sample name="RubricFields" column>
                        <Card>
                            <RubricFields
                                rubric={sampleRubric}
                                values={expectedSignals}
                                notes="builder test entry"
                                errors={{ hype: 'The hype field must be between 1 and 100.' }}
                            />
                        </Card>
                    </Sample>
                    <Sample name="AdminShell" column>
                        <AdminShell title="Components">
                            <PageHeader
                                title="Sources"
                                subtitle="The frame of the /admin screens, with links to the admin areas."
                            />
                        </AdminShell>
                    </Sample>
                    <Sample name="AdminTile and AdminTiles" column>
                        <AdminTiles>
                            <AdminTile href="/admin/sources" label="Sources" value="214" note="3 failing" />
                            <AdminTile href="/admin/reports" label="Reports" value="2" note="open reports" />
                            <AdminTile
                                href="/admin/jobs"
                                label="Jobs"
                                value="12"
                                note="failed in 24 h · 1,204 waiting, 4 running"
                            />
                        </AdminTiles>
                    </Sample>
                    <Sample name="StorySignals" column>
                        <StorySignals signals={{ facts: 82, hype: 19, ai: 7, aiUnsure: false }} />
                        <StorySignals signals={{ facts: 64, hype: null, ai: 91, aiUnsure: true }} />
                        <StorySignals signals={{ facts: null, hype: null, ai: null, aiUnsure: false }} />
                    </Sample>
                    <Sample name="SignalComparison" column>
                        <SignalComparison
                            rows={[
                                { signal: 'facts', value: 71, reference: 58 },
                                { signal: 'hype', value: 22, reference: 41 },
                                { signal: 'ai', value: 9, reference: 17 },
                            ]}
                        />
                    </Sample>
                    <Sample name="ProposalChoice (AgentChat)" column>
                        <ProposalSample />
                    </Sample>
                    <Sample name="AgentComposer (AgentChat)" column>
                        <ComposerSample />
                    </Sample>
                    <Sample
                        name="StoryCover: our copy of the picture, the generated cover, a picture that fails"
                        column
                    >
                        <Row>
                            {[
                                { id: 1, ...picture },
                                { id: 2, image: '', imageSrcset: '' },
                                { id: 3, image: '/img/00000000000000000000000000000000-480.webp', imageSrcset: '' },
                            ].map((c) => (
                                <Card key={c.id} padding="none">
                                    <StoryCover
                                        storyId={c.id}
                                        image={c.image}
                                        srcSet={c.imageSrcset}
                                        sizes={COVER_SIZES.tall}
                                        height="120px"
                                    />
                                </Card>
                            ))}
                        </Row>
                    </Sample>
                    <Sample name="StreamTile" column>
                        <StreamTile story={streamStories[4]} variant="tall" />
                        <StreamTile story={streamStories[2]} variant="side" showWhyEverywhere />
                    </Sample>
                    <Sample name="StreamTile on the Agent page (no agent button)" column>
                        <StreamTile
                            story={streamStories[4]}
                            variant="tall"
                            agent={false}
                            whyLabel="Why was it shown?"
                            showWhyEverywhere
                        />
                    </Sample>
                    <Sample name="RuleList" column>
                        <RuleList
                            rules={sampleRules}
                            counts={{
                                1: {
                                    hidden: 0,
                                    shown: 0,
                                    lowered: 11,
                                    raised: 0,
                                    since: '2026-12-02',
                                    text: 'would turn down 11 stories since',
                                },
                            }}
                        />
                        <RuleList rules={[]} />
                    </Sample>
                    <Sample name="PeriodBars" column>
                        <PeriodBars
                            unit="week"
                            bars={[
                                { start: '2026-11-11', arrived: 410, read: 38 },
                                { start: '2026-11-18', arrived: 388, read: 41 },
                                { start: '2026-11-25', arrived: 452, read: 29 },
                                { start: '2026-12-02', arrived: 431, read: 47 },
                                { start: '2026-12-09', arrived: 120, read: 9 },
                            ]}
                        />
                    </Sample>
                    <Sample name="StreamMosaic" column>
                        <StreamMosaic stories={streamStories} layout={0} />
                    </Sample>
                    <Sample name="StreamMosaic with fewer than seven (mosaicSlots; every size: /dev/mosaic)" column>
                        <StreamMosaic stories={streamStories.slice(0, 4)} layout={1} />
                        <StreamMosaic stories={streamStories.slice(0, 3)} layout={2} />
                    </Sample>
                    <Sample name="StreamGrid (paid)" column>
                        <StreamGrid stories={streamStories.slice(0, 6)} />
                    </Sample>
                    <Sample name="StreamList (paid)" column>
                        <StreamList stories={streamStories.slice(0, 5)} />
                    </Sample>
                    <Sample name="StreamStack (phones: swipe the top card, or Previous / Next)" column>
                        <div className="app-stack-sample">
                            <StreamStack stories={streamStories.slice(0, 5)} />
                        </div>
                    </Sample>
                    <Sample name="UpgradeChoice" column>
                        <UpgradeChoice enabled prices={samplePrices} />
                        <UpgradeChoice enabled={false} prices={{ monthly: null, yearly: null }} />
                    </Sample>
                    <Sample name="PlanBox" column>
                        <PlanBox plan="free" billing={sampleBilling(null)} agentCaps={sampleCaps} />
                        <PlanBox
                            plan="free"
                            billing={sampleBilling(null, {
                                pending: true,
                                canUpgrade: false,
                            })}
                            agentCaps={sampleCaps}
                            checkout={{ waiting: true, stopped: false, unpaid: false }}
                        />
                        <PlanBox
                            plan="free"
                            billing={sampleBilling(null)}
                            agentCaps={sampleCaps}
                            checkout={{ waiting: true, stopped: true, unpaid: false }}
                        />
                        <PlanBox
                            plan="free"
                            billing={sampleBilling(null, { lastCheckout: 'canceled' })}
                            agentCaps={sampleCaps}
                            checkout={{ waiting: false, stopped: false, unpaid: true }}
                        />
                        <PlanBox plan="paid" billing={sampleBilling({})} agentCaps={sampleCaps} />
                        <PlanBox
                            plan="paid"
                            billing={sampleBilling({
                                status: 'canceled',
                                live: false,
                                cancelled: true,
                                canKeep: true,
                                nextPaymentDate: null,
                                canSwitch: false,
                            })}
                            agentCaps={sampleCaps}
                        />
                        <PlanBox
                            plan="paid"
                            billing={sampleBilling({
                                pastDue: true,
                                graceEnds: '2027-01-18T09:00:00Z',
                                canSwitch: false,
                                paymentMethod: 'SEPA DE…1234',
                            })}
                            agentCaps={sampleCaps}
                        />
                        <PlanBox
                            plan="paid"
                            billing={sampleBilling({ methodInvalid: true, canSwitch: false })}
                            agentCaps={sampleCaps}
                        />
                        <PlanBox
                            plan="free"
                            billing={sampleBilling(
                                {
                                    pastDue: true,
                                    paidAhead: false,
                                    paidUntil: '2026-12-11T09:00:00Z',
                                    graceEnds: '2026-12-18T09:00:00Z',
                                    canSwitch: false,
                                },
                                { canUpgrade: false },
                            )}
                            agentCaps={sampleCaps}
                        />
                        <PlanBox
                            plan="free"
                            billing={sampleBilling(null, { endedByBank: true })}
                            agentCaps={sampleCaps}
                        />
                        <PlanBox
                            plan="paid"
                            billing={sampleBilling(
                                { status: 'canceled', live: false, canSwitch: false, canChangeMethod: false },
                                { endedByBank: true },
                            )}
                            agentCaps={sampleCaps}
                        />
                    </Sample>
                    <Sample name="HandleField" column>
                        <HandleField hint="Type to check whether a handle is free." />
                        <HandleField initial="mara" error="This handle is taken." />
                    </Sample>
                    <Sample name="SocialButtons">
                        <SocialButtons providers={['google', 'github', 'microsoft']} />
                    </Sample>
                    <Sample name="GuestShell" column>
                        <GuestShell title="Components">
                            <PageHeader title="Sign in" subtitle="The frame of the screens for guests." />
                        </GuestShell>
                    </Sample>
                    <Sample name="GuestShell auth" column>
                        <GuestShell title="Components" auth>
                            <PageHeader title="Sign in" />
                            <Card className="app-authform">
                                <p className="body">On small screens: centred logo and heading, no links, no card.</p>
                            </Card>
                        </GuestShell>
                    </Sample>
                    <SocialSamples />
                    <LegalSamples />
                    <Sample name="UserShell" column>
                        <UserShell title="Components" area="stream">
                            <PageHeader
                                title="Stream"
                                subtitle="The frame of every signed-in screen, with the SideNav and the handle."
                            />
                        </UserShell>
                    </Sample>
                </Group>
            </div>
        </div>
    );
}

const sampleScript = `def expand(page):
    links = []
    for a in page.select("article a"):
        links.append(keep(a.attr("href"), title=a.text))
    return links`;

function ExpanderSettingsSample() {
    const form = useForm(emptySettings());

    return (
        <ExpanderSettingsFields
            form={form}
            sources={[
                { id: 1, title: 'TLDR Tech', isDigest: true },
                { id: 2, title: 'Heise online', isDigest: false },
            ]}
        />
    );
}
