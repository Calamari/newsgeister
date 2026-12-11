import { Chip, CoverArt, IconButton, MOSAIC_LAYOUTS } from '@ds';
import type { CoverPalette, TileVariant } from '@ds';
import { useState } from 'react';
import type { CSSProperties } from 'react';

import { send } from '../lib/http';
import type { StreamStory } from '../types/stream';
import { StorySignals } from './StorySignals';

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

const palettes: CoverPalette[] = ['dawn', 'mint', 'lilac', 'harbour', 'ember', 'mist'];

/** "06:40" today, "Yesterday", else the weekday and date. */
export function storyTime(iso: string, now = new Date()): string {
    const at = new Date(iso);
    const day = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
    const days = Math.round((day(now) - day(at)) / 86_400_000);
    if (days <= 0) {
        return at.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' });
    }
    if (days === 1) {
        return 'Yesterday';
    }

    return at.toLocaleDateString('en-GB', { weekday: 'short', day: 'numeric', month: 'short' });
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
    /** The words before the "why" line. */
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
    whyLabel = 'Why?',
    onRecommend,
}: TileProps) {
    const v = TILE[variant];
    const tags = [story.type, ...story.labels].filter(Boolean).slice(0, 3);
    const showWhy = story.why !== '' && (v.why || showWhyEverywhere);

    return (
        <article
            ref={tileRef}
            data-story={story.id}
            className={`ng-tile ng-tile--${variant}${variant === 'side' ? ' app-tile--side' : ''}`}
            style={style}
        >
            {v.cover !== 'none' && (
                <CoverArt
                    image={story.image || undefined}
                    palette={palettes[story.id % palettes.length]}
                    sunX={15 + ((story.id * 37) % 70)}
                    height={v.h}
                    side={v.cover === 'side'}
                />
            )}
            <div className="ng-tile__main">
                <div className="ng-tile__body">
                    <StoryMeta story={story} />
                    <h2 className={`ng-tile__title ${v.title}`}>
                        <a href={`/items/${story.id}/open`}>{story.title}</a>
                    </h2>
                    {v.what && story.what && (
                        <p
                            className="body ng-soft"
                            lang={story.whatKind === 'summary' ? undefined : story.language || undefined}
                        >
                            {story.what}
                        </p>
                    )}
                    {v.tags && tags.length > 0 && (
                        <div className="ng-tile__tags">
                            {tags.map((tag) => (
                                <Chip key={tag}>{labelText(tag)}</Chip>
                            ))}
                        </div>
                    )}
                    <div className="ng-tile__signals">
                        <StorySignals signals={story.signals} />
                    </div>
                    {showWhy && (
                        <p className="ng-tile__why meta">
                            <span className="ng-why">{whyLabel} </span>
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
    const meta = [
        story.source,
        storyTime(story.publishedAt),
        story.readingMinutes ? `${story.readingMinutes} min read` : null,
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
            <IconButton
                icon="save"
                label={saved ? 'Saved: take out of Saved' : 'Save for later'}
                pressed={saved}
                onClick={toggleSave}
            />
            <IconButton icon="like" label="Like: more like this" pressed={vote === 1} onClick={() => castVote(1)} />
            <IconButton
                icon="dislike"
                label="Dislike: less like this"
                pressed={vote === -1}
                onClick={() => castVote(-1)}
            />
            {onRecommend && (
                <IconButton icon="send" label="Recommend to friends" onClick={() => onRecommend(story.id)} />
            )}
            {agent && (
                <IconButton
                    icon="agent"
                    label="Tell the agent what is wrong with it"
                    href={`/agent?item=${story.id}`}
                />
            )}
        </div>
    );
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
 * of the three layouts. In the one-column layout of narrow screens a side
 * tile puts its picture above the text (app-tile--side, in CSS).
 */
export function StreamMosaic({ stories, layout = 0, showWhyEverywhere, tileRef, onRecommend }: MosaicProps) {
    const slots = MOSAIC_LAYOUTS[layout] ?? MOSAIC_LAYOUTS[0];

    return (
        <div className="ng-mosaic">
            {stories.slice(0, slots.length).map((story, i) => (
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
