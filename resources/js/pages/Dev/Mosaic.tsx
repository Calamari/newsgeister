import { Logo, PageHeader, SideNav } from '@ds';
import type { NavItem } from '@ds';
import { Head } from '@inertiajs/react';

import { usePhoneNav } from '../../components/PhoneNav';
import { StreamMosaic } from '../../components/StreamTile';
import type { StreamStory } from '../../types/stream';
import cover480 from './samples/cover-480.webp';
import cover960 from './samples/cover-960.webp';

/*
 * Every Mosaic block the stream can show (1 to 7 stories, in each of the
 * three layouts) with a realistic mix of stories, in the stream's own
 * frame, so tests/browser/mosaic-gaps.cjs can measure them at each screen
 * width. Local only (routes.Web), like /dev/components.
 */

const titles = [
    'City council approves night-bus pilot for the northern districts after a two-year debate',
    'Rents rise more slowly',
    'Aktuelle Stunde zum Bürokratieabbau',
    'What the new rental index means for tenants, landlords and the cities that set it',
    'The local club signs a new coach',
    'Open-source database ships its replication rewrite',
    'Ferry line to the islands opens',
    'Why spring now arrives eleven days earlier than in 1990, according to three weather stations',
    'AfD leader joins talks with state premiers for first time',
    'December timetable brings earlier first trains',
    'Ten productivity habits for your mornings',
    'Can State Democrats Really Make American Life More Affordable?',
];

const whats = [
    'Six new night lines start as a one-year pilot in spring, running every thirty minutes until 3 a.m. on weekends.',
    'The index grew by 3.1 percent, down from 5.4.',
    '',
    'Newly Democratic statehouses could be forced to take up issues that a divided federal government has been unable to tackle, like regulating A.I. and subsidizing health care.',
    'She coached the youth team for six years.',
    'A week of restored classics, with talks after each screening.',
];

const whys = [
    'From your source Stadtbote.',
    'Your topic "transit".',
    'Close to stories you liked. New from a source you added this week, so it gets a little lift.',
    '',
    'New from Volt Weekly. High hype, so ranked low.',
];

const picture = { image: cover960, imageSrcset: `${cover480} 480w, ${cover960} 960w` };

/** The n-th story of the fixture: titles, texts and pictures vary with n. */
function story(n: number): StreamStory {
    return {
        id: 1000 + n,
        source: ['Stadtbote', 'The New York Times', 'ZDFheute Nachrichten', 'Al Jazeera', 't3n'][n % 5],
        title: titles[n % titles.length],
        publishedAt: '2026-12-10T08:00:00Z',
        readingMinutes: n % 4 === 0 ? null : 1 + (n % 7),
        ...(n % 3 === 2 ? { image: '', imageSrcset: '' } : picture),
        what: whats[n % whats.length],
        whatKind: n % 4 === 1 ? 'excerpt' : 'summary',
        type: n % 3 === 0 ? 'news' : 'analysis',
        labels: n % 2 === 0 ? ['transit', 'housing'] : [],
        labelTitles: n % 2 === 0 ? ['Transit', 'Housing'] : [],
        signals:
            n % 5 === 3
                ? { facts: null, hype: null, ai: null, aiUnsure: false }
                : {
                      facts: 40 + ((n * 7) % 50),
                      hype: 10 + ((n * 11) % 70),
                      ai: n % 4 === 0 ? null : 5,
                      aiUnsure: false,
                  },
        saved: false,
        vote: 0,
        language: 'en',
        whatLanguage: 'en',
        why: whys[n % whys.length],
        read: false,
    };
}

const nav: NavItem[] = [
    { key: 'stream', label: 'Stream', icon: 'stream', href: '#' },
    { key: 'sources', label: 'Sources', icon: 'sources', href: '#' },
    { key: 'friends', label: 'Friends', icon: 'friends', href: '#' },
    { key: 'stats', label: 'Stats', icon: 'stats', href: '#' },
    { key: 'agent', label: 'Agent', icon: 'agent', href: '#' },
    { key: 'settings', label: 'Settings', icon: 'settings', href: '#' },
];

export default function Mosaic() {
    const phone = usePhoneNav();
    const cases = [0, 1, 2].flatMap((layout) => [7, 6, 5, 4, 3, 2, 1].map((size) => ({ layout, size })));

    return (
        <div className="ng-shell">
            <Head title="Mosaic blocks" />
            <div className="ng-shell__inner">
                <header className="ng-shell__header">
                    <div className="app-shellstart">
                        {phone.button}
                        <Logo />
                    </div>
                    <div className="ng-shell__user table">
                        <span className="ng-shell__vis">Local only</span>
                    </div>
                </header>
                <div className="ng-shell__body">
                    {phone.panel({ children: <SideNav items={nav} active="stream" /> })}
                    <main className="ng-shell__main app-stack">
                        <PageHeader
                            title="Mosaic blocks"
                            subtitle="Each block size in each layout, as the stream shows them. tests/browser/mosaic-gaps.cjs measures them."
                        />
                        {cases.map(({ layout, size }, c) => (
                            <section
                                key={`${layout}-${size}`}
                                data-case={`layout ${layout + 1}, ${size} ${size === 1 ? 'story' : 'stories'}`}
                                className="app-stack"
                            >
                                <h2 className="title-section">
                                    Layout {layout + 1}, {size} {size === 1 ? 'story' : 'stories'}
                                </h2>
                                <StreamMosaic
                                    stories={Array.from({ length: size }, (_, i) => story(c * 7 + i))}
                                    layout={layout}
                                />
                            </section>
                        ))}
                    </main>
                </div>
            </div>
        </div>
    );
}
