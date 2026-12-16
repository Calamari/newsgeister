import { Chip, IconButton, MOSAIC_LAYOUTS } from '@ds';
import type { TileVariant } from '@ds';
import { useState } from 'react';
import type { CSSProperties } from 'react';

import { send } from '../lib/http';
import { useLocale, useTexts } from '../lib/i18n';
import type { Locale } from '../lib/i18n';
import { localeTag } from '../lib/format';
import type { StreamStory } from '../types/stream';
import { COVER_SIZES, StoryCover } from './StoryCover';
import { StorySignals } from './StorySignals';

const texts = {
    en: {
        why: 'Why?',
        minutes: (n: number) => `${n} min read`,
        via: (site: string, digest: string) => `${site} via ${digest}`,
        saved: 'Saved: take out of Saved',
        save: 'Save for later',
        like: 'Like: more like this',
        dislike: 'Dislike: less like this',
        recommend: 'Recommend to friends',
        agent: 'Tell the agent what is wrong with it',
        types: {} as Record<string, string>,
    },
    de: {
        why: 'Warum?',
        minutes: (n: number) => `${n} Min. Lesezeit`,
        via: (site: string, digest: string) => `${site} via ${digest}`,
        saved: 'Gemerkt: aus Gemerkt nehmen',
        save: 'Für später merken',
        like: 'Gefällt mir: mehr davon',
        dislike: 'Gefällt mir nicht: weniger davon',
        recommend: 'Freunden empfehlen',
        agent: 'Dem Agenten sagen, was daran nicht stimmt',
        types: {
            report: 'Bericht',
            opinion: 'Meinung',
            announcement: 'Ankündigung',
            press_release: 'Pressemitteilung',
            listicle: 'Liste',
            sponsored: 'Gesponsert',
            review: 'Rezension',
            interview: 'Interview',
            other: 'Sonstiges',
        } as Record<string, string>,
    },
};

/** What each tile size shows, as in the design system's StoryTile. */
const TILE: Record<
    TileVariant,
    { cover: 'top' | 'side' | 'none'; h: string; title: string; what: boolean; tags: boolean; why: boolean }
> = {
    feature: { cover: 'top', h: '230px', title: 'tile-title-xl', what: true, tags: true, why: true },
    tall: { cover: 'top', h: '170px', title: 'tile-title-lg', what: true, tags: true, why: true },
    side: { cover: 'side', h: '0', title: 'tile-title-lg', what: true, tags: false, why: false },
    small: { cover: 'top', h: '72px', title: 'tile-title-sm', what: false, tags: false, why: false },
    text: { cover: 'none', h: '0', title: 'tile-title-md', what: false, tags: false, why: true },
};

/** "06:40" today, "Yesterday", else the weekday and date. */
export function storyTime(iso: string, locale: Locale, now = new Date()): string {
    const tag = localeTag[locale];
    const at = new Date(iso);
    const day = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
    const days = Math.round((day(now) - day(at)) / 86_400_000);
    if (days <= 0) {
        return at.toLocaleTimeString(tag, { hour: '2-digit', minute: '2-digit' });
    }
    if (days === 1) {
        return locale === 'de' ? 'Gestern' : 'Yesterday';
    }

    return at.toLocaleDateString(tag, { weekday: 'short', day: 'numeric', month: 'short' });
}

/** "open_source" → "Open source". */
export function labelText(label: string): string {
    const text = label.replace(/_/g, ' ');

    return text.charAt(0).toUpperCase() + text.slice(1);
}

interface TileProps {
    story: StreamStory;
    variant?: TileVariant;
    /** Show "Why?" also on the sizes that leave it out. */
    showWhyEverywhere?: boolean;
    style?: CSSProperties;
    tileRef?: (element: HTMLElement | null) => void;
    /** Offer "Tell the agent"; off where the tile is the agent's story. */
    agent?: boolean;
    /** The words before the "why" line; "Why?" if left out. */
    whyLabel?: string;
    /** Offers Recommend, which opens the recommend dialog. */
    onRecommend?: (itemId: number) => void;
}

/**
 * The design system's StoryTile for stream stories, whose signals may be
 * missing ("Not scored yet", "AI ?") and whose actions save and vote on the
 * server. The title goes through /items/{id}/open, which records the open.
 */
export function StreamTile({
    story,
    variant = 'tall',
    showWhyEverywhere = false,
    style,
    tileRef,
    agent = true,
    whyLabel,
    onRecommend,
}: TileProps) {
    const t = useTexts(texts);
    const v = TILE[variant];
    const tags = [
        ...(story.type ? [{ key: `type:${story.type}`, text: t.types[story.type] ?? labelText(story.type) }] : []),
        ...story.labels.map((label, i) => ({ key: label, text: story.labelTitles?.[i] || labelText(label) })),
    ].slice(0, 3);
    const showWhy = story.why !== '' && (v.why || showWhyEverywhere);

    return (
        <article
            ref={tileRef}
            data-story={story.id}
            className={`ng-tile ng-tile--${variant}${variant === 'side' ? ' app-tile--side' : ''}`}
            style={style}
        >
            {v.cover !== 'none' && (
                <StoryCover
                    storyId={story.id}
                    image={story.image}
                    srcSet={story.imageSrcset}
                    sizes={COVER_SIZES[variant as keyof typeof COVER_SIZES]}
                    height={v.h}
                    side={v.cover === 'side'}
                />
            )}
            <div className="ng-tile__main">
                <div className="ng-tile__body">
                    <StoryMeta story={story} />
                    <h2 className={`ng-tile__title ${v.title}`} lang={story.language || undefined}>
                        <a href={`/items/${story.id}/open`}>{story.title}</a>
                    </h2>
                    {v.what && story.what && (
                        <p className="body ng-soft" lang={story.whatLanguage || undefined}>
                            {story.what}
                        </p>
                    )}
                    {v.tags && tags.length > 0 && (
                        <div className="ng-tile__tags">
                            {tags.map((tag) => (
                                <Chip key={tag.key}>{tag.text}</Chip>
                            ))}
                        </div>
                    )}
                    <div className="ng-tile__signals">
                        <StorySignals signals={story.signals} />
                    </div>
                    {showWhy && (
                        <p className="ng-tile__why meta">
                            <span className="ng-why">{whyLabel ?? t.why} </span>
                            {story.why}
                        </p>
                    )}
                </div>
                <StoryActions story={story} agent={agent} onRecommend={onRecommend} />
            </div>
        </article>
    );
}

/** Source, time and reading time: the line above a story's title. */
export function StoryMeta({ story }: { story: StreamStory }) {
    const t = useTexts(texts);
    const locale = useLocale();
    const meta = [
        story.via ? t.via(story.source, story.via) : story.source,
        storyTime(story.publishedAt, locale),
        story.readingMinutes ? t.minutes(story.readingMinutes) : null,
    ].filter(Boolean);

    return (
        <div className="meta ng-muted">
            <span className="ng-tile__source">{meta[0]}</span>
            {meta.slice(1).map((part) => ` · ${part}`)}
        </div>
    );
}

interface ActionsProps {
    story: StreamStory;
    agent?: boolean;
    onRecommend?: (itemId: number) => void;
}

/** Save, Like, Dislike, Recommend and Tell the agent, which save and vote on the server. */
export function StoryActions({ story, agent = true, onRecommend }: ActionsProps) {
    const t = useTexts(texts);
    const [saved, setSaved] = useState(story.saved);
    const [vote, setVote] = useState(story.vote);

    const toggleSave = () => {
        const next = !saved;
        setSaved(next);
        send(next ? 'PUT' : 'DELETE', `/items/${story.id}/save`).catch(() => setSaved(!next));
    };
    const castVote = (value: number) => {
        const before = vote;
        const next = vote === value ? 0 : value;
        setVote(next);
        send('PUT', `/items/${story.id}/vote`, { value: next }).catch(() => setVote(before));
    };

    return (
        <div className="ng-tile__actions">
            <IconButton icon="save" label={saved ? t.saved : t.save} pressed={saved} onClick={toggleSave} />
            <IconButton icon="like" label={t.like} pressed={vote === 1} onClick={() => castVote(1)} />
            <IconButton icon="dislike" label={t.dislike} pressed={vote === -1} onClick={() => castVote(-1)} />
            {onRecommend && <IconButton icon="send" label={t.recommend} onClick={() => onRecommend(story.id)} />}
            {agent && <IconButton icon="agent" label={t.agent} href={`/agent?item=${story.id}`} />}
        </div>
    );
}

type Slot = [TileVariant, string, string];

/**
 * Arrangements for blocks of fewer than seven stories (the last page of the
 * stream, Saved, a page whose item went away). The design system's layouts
 * place seven tiles; with fewer, their empty slots leave holes. Each of
 * these fills whole rows of the 6-column grid, one row at a time, best
 * story first in the biggest tile: a feature (4 columns) beside a tall
 * (2), then rows of a side (4) and a small (2), or of three smalls. No
 * tile spans two rows beside shorter ones, and every tile in a row has a
 * cover, which grows to the row's height (components.css), so no tile is
 * left with blank space inside.
 */
const PARTIAL: Record<number, Slot[]> = {
    1: [['feature', '1 / span 6', '1']],
    2: [
        ['feature', '1 / span 4', '1'],
        ['tall', '5 / span 2', '1'],
    ],
    3: [
        ['feature', '1 / span 4', '1'],
        ['tall', '5 / span 2', '1'],
        ['side', '1 / span 6', '2'],
    ],
    4: [
        ['feature', '1 / span 4', '1'],
        ['tall', '5 / span 2', '1'],
        ['side', '1 / span 4', '2'],
        ['small', '5 / span 2', '2'],
    ],
    5: [
        ['feature', '1 / span 4', '1'],
        ['tall', '5 / span 2', '1'],
        ['small', '1 / span 2', '2'],
        ['small', '3 / span 2', '2'],
        ['small', '5 / span 2', '2'],
    ],
    6: [
        ['feature', '1 / span 4', '1'],
        ['tall', '5 / span 2', '1'],
        ['side', '1 / span 4', '2'],
        ['small', '5 / span 2', '2'],
        ['small', '1 / span 2', '3'],
        ['side', '3 / span 4', '3'],
    ],
};

/** "1 / span 4" → "3 / span 4": the same place counted from the right. */
function mirror(column: string): string {
    const [start, span] = column.split(' / span ').map(Number);
    const width = span || 1;

    return `${7 - (start + width - 1)} / span ${width}`;
}

/**
 * The slots for a block of n stories in layout (0–2): the design system's
 * for seven, else an arrangement without holes (PARTIAL). In layout 1, as
 * in its block of seven, the feature is on the right: its first row is
 * mirrored, the rows below read left to right in rank order.
 */
export function mosaicSlots(n: number, layout: number): Slot[] {
    const full = MOSAIC_LAYOUTS[layout] ?? MOSAIC_LAYOUTS[0];
    if (n >= full.length) {
        return full as Slot[];
    }
    if (n <= 0) {
        return [];
    }
    const slots = PARTIAL[n];

    return layout === 1
        ? slots.map(([variant, column, row]) => [variant, row === '1' ? mirror(column) : column, row])
        : slots;
}

interface MosaicProps {
    /** Up to seven stories, best first: the first gets the biggest tile. */
    stories: StreamStory[];
    layout?: number;
    showWhyEverywhere?: boolean;
    tileRef?: (element: HTMLElement | null) => void;
    onRecommend?: (itemId: number) => void;
}

/**
 * The design system's Mosaic for stream stories: one block of seven in one
 * of the three layouts, or, for fewer stories, an arrangement that fills
 * its rows (mosaicSlots). The tiles are in rank order in the DOM, so on
 * narrow screens, where the Mosaic is one column, they read best first. In
 * that layout a side tile puts its picture above the text (app-tile--side,
 * in CSS).
 */
export function StreamMosaic({ stories, layout = 0, showWhyEverywhere, tileRef, onRecommend }: MosaicProps) {
    const shown = stories.slice(0, MOSAIC_LAYOUTS[0].length);
    const slots = mosaicSlots(shown.length, layout);

    return (
        <div className="ng-mosaic">
            {shown.map((story, i) => (
                <StreamTile
                    key={story.id}
                    story={story}
                    variant={slots[i][0]}
                    style={{ gridColumn: slots[i][1], gridRow: slots[i][2] }}
                    showWhyEverywhere={showWhyEverywhere}
                    tileRef={tileRef}
                    onRecommend={onRecommend}
                />
            ))}
        </div>
    );
}
