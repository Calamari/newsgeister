import { Button } from '@ds';
import { useEffect, useRef, useState } from 'react';
import type { CSSProperties, KeyboardEvent, MouseEvent, PointerEvent } from 'react';

import { useTexts } from '../lib/i18n';
import type { StreamStory } from '../types/stream';
import { EmptyState } from './EmptyState';
import { StreamTile } from './StreamTile';

const texts = {
    en: {
        label: 'Stories, one card at a time',
        hint: 'Swipe the card away for the next story.',
        previous: 'Previous',
        next: 'Next',
        position: (at: number, of: number, more: boolean) => `${at} of ${of}${more ? '+' : ''}`,
        loading: 'Loading…',
        more: 'Load more stories',
        doneTitle: 'You are through',
        doneText: 'That was every story in your stream for now.',
        again: 'Start over',
    },
    de: {
        label: 'Artikel, eine Karte nach der anderen',
        hint: 'Wisch die Karte weg für den nächsten Artikel.',
        previous: 'Zurück',
        next: 'Weiter',
        position: (at: number, of: number, more: boolean) => `${at} von ${of}${more ? '+' : ''}`,
        loading: 'Wird geladen…',
        more: 'Weitere Artikel laden',
        doneTitle: 'Du bist durch',
        doneText: 'Das waren alle Artikel in deinem Stream für den Moment.',
        again: 'Von vorn',
    },
};

/** How many cards show: the top one and the ones peeking out below it. */
const SHOWN = 3;
/** A drag this far (share of the card's width) throws the card away. */
const THROW_AT = 0.3;
/** A quick flick throws the card away even when short (px per ms). */
const FLICK = 0.5;
/** Movement before a press counts as a drag rather than a tap. */
const DRAG_FROM = 8;
/** Load the next page while this many cards are still left. */
const PRELOAD = 4;
/** How long a thrown card takes to leave; the same as .app-cardstack__card's transition. */
const THROW_MS = 220;

interface Props {
    stories: StreamStory[];
    hasMore?: boolean;
    loading?: boolean;
    /** Loads the next page of stories, appended to `stories`. */
    onMore?: () => void;
    showWhyEverywhere?: boolean;
    tileRef?: (element: HTMLElement | null) => void;
    onRecommend?: (itemId: number) => void;
}

interface Drag {
    pointer: number;
    x: number;
    y: number;
    at: number;
    dragging: boolean;
}

/**
 * The stream as a stack of cards (phones): the top story in a tall tile,
 * the next two peeking out below it. Swiping the top card away, either
 * way, shows the next story; swiping says nothing about the story (Like
 * and Dislike do that), so both directions are the same. Previous and Next
 * do the same for keyboards and anyone who doesn't swipe, as do the arrow
 * keys. Only the top card counts as seen (tileRef), as the ones below are
 * mostly hidden. The next page loads before the stack runs out.
 */
export function StreamStack({ stories, hasMore, loading, onMore, showWhyEverywhere, tileRef, onRecommend }: Props) {
    const t = useTexts(texts);
    const [index, setIndex] = useState(0);
    const [dx, setDx] = useState(0);
    const [thrown, setThrown] = useState<-1 | 0 | 1>(0);
    const [dragging, setDragging] = useState(false);
    const drag = useRef<Drag | null>(null);
    const moved = useRef(false);
    const top = useRef<HTMLDivElement>(null);
    const section = useRef<HTMLElement>(null);
    // The number of stories when the next page was last asked for: a page
    // that failed to load isn't asked for again and again.
    const askedAt = useRef(-1);
    const left = stories.length - index;

    useEffect(() => {
        if (hasMore && !loading && left <= PRELOAD && askedAt.current !== stories.length) {
            askedAt.current = stories.length;
            onMore?.();
        }
    }, [hasMore, loading, left, stories.length, onMore]);

    useEffect(() => {
        if (thrown === 0) {
            return;
        }
        const timer = window.setTimeout(() => {
            setIndex((i) => i + 1);
            setThrown(0);
            setDx(0);
        }, THROW_MS);

        return () => window.clearTimeout(timer);
    }, [thrown]);

    const reducedMotion = () => window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    // Keep focus in the stack when it is on the card that leaves or on a
    // button that is about to be disabled, so the arrow keys go on working.
    const keepFocus = (next: number) => {
        const active = document.activeElement;
        if (!active || !section.current?.contains(active) || active === section.current) {
            return;
        }
        const disables =
            (active.matches('[data-stack="previous"]') && next <= 0) ||
            (active.matches('[data-stack="next"]') && next >= stories.length);
        if (top.current?.contains(active) || disables) {
            section.current.focus();
        }
    };
    const throwCard = (direction: -1 | 1) => {
        if (thrown !== 0 || index >= stories.length) {
            return;
        }
        keepFocus(index + 1);
        if (reducedMotion()) {
            setIndex(index + 1);
            setDx(0);
            return;
        }
        setThrown(direction);
    };
    const back = () => {
        if (thrown === 0 && index > 0) {
            keepFocus(index - 1);
            setIndex(index - 1);
            setDx(0);
        }
    };

    const onPointerDown = (event: PointerEvent<HTMLDivElement>) => {
        if (thrown !== 0 || (event.pointerType === 'mouse' && event.button !== 0)) {
            return;
        }
        moved.current = false;
        drag.current = {
            pointer: event.pointerId,
            x: event.clientX,
            y: event.clientY,
            at: event.timeStamp,
            dragging: false,
        };
    };
    const onPointerMove = (event: PointerEvent<HTMLDivElement>) => {
        const d = drag.current;
        if (!d || d.pointer !== event.pointerId) {
            return;
        }
        const x = event.clientX - d.x;
        const y = event.clientY - d.y;
        if (!d.dragging) {
            if (Math.abs(y) > DRAG_FROM && Math.abs(y) > Math.abs(x)) {
                drag.current = null;
                return;
            }
            if (Math.abs(x) < DRAG_FROM) {
                return;
            }
            d.dragging = true;
            moved.current = true;
            setDragging(true);
            event.currentTarget.setPointerCapture(event.pointerId);
        }
        setDx(x);
    };
    const onPointerUp = (event: PointerEvent<HTMLDivElement>) => {
        const d = drag.current;
        drag.current = null;
        if (!d || !d.dragging) {
            return;
        }
        setDragging(false);
        // A touch drag usually ends without a click: don't let the flag
        // swallow a later one.
        window.setTimeout(() => {
            moved.current = false;
        });
        const x = event.clientX - d.x;
        const width = top.current?.offsetWidth || 1;
        const speed = Math.abs(x) / Math.max(event.timeStamp - d.at, 1);
        if (Math.abs(x) > width * THROW_AT || (speed > FLICK && Math.abs(x) > DRAG_FROM * 3)) {
            throwCard(x < 0 ? -1 : 1);
        } else {
            setDx(0);
        }
    };
    const onPointerCancel = () => {
        drag.current = null;
        setDragging(false);
        setDx(0);
    };
    // A drag that started on the title or a button isn't a tap on it.
    const onClickCapture = (event: MouseEvent) => {
        if (moved.current && event.detail !== 0) {
            event.preventDefault();
            event.stopPropagation();
            moved.current = false;
        }
    };
    const onKeyDown = (event: KeyboardEvent<HTMLElement>) => {
        if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) {
            return;
        }
        if (event.key === 'ArrowRight') {
            event.preventDefault();
            throwCard(1);
        } else if (event.key === 'ArrowLeft') {
            event.preventDefault();
            back();
        }
    };

    if (stories.length === 0) {
        return null;
    }
    if (index >= stories.length && !hasMore) {
        return (
            <EmptyState
                title={t.doneTitle}
                text={t.doneText}
                actions={<Button onClick={() => setIndex(0)}>{t.again}</Button>}
            />
        );
    }

    const width = top.current?.offsetWidth || 1;
    // How far the drag has gone towards a throw: the cards below move up as much.
    const progress = thrown !== 0 ? 1 : Math.min(Math.abs(dx) / (width * THROW_AT), 1);
    const shown = stories.slice(index, index + SHOWN);

    return (
        <section ref={section} tabIndex={-1} className="app-cardstack" aria-label={t.label} onKeyDown={onKeyDown}>
            <p className="meta ng-muted app-cardstack__hint">{t.hint}</p>
            <div className="app-cardstack__cards">
                {shown.length === 0 && (
                    <div className="app-cardstack__loading">
                        {loading ? (
                            <p className="body ng-soft">{t.loading}</p>
                        ) : (
                            <Button onClick={onMore}>{t.more}</Button>
                        )}
                    </div>
                )}
                {shown.map((story, depth) => {
                    const isTop = depth === 0;
                    const style = {
                        '--stack-depth': isTop ? 0 : depth - progress,
                        '--stack-x': isTop ? (thrown !== 0 ? `${thrown * 130}%` : `${dx}px`) : '0px',
                        '--stack-turn': isTop ? `${thrown !== 0 ? thrown * 12 : dx / 24}deg` : '0deg',
                        zIndex: SHOWN - depth,
                    } as CSSProperties;

                    return (
                        <div
                            key={story.id}
                            ref={isTop ? top : undefined}
                            className={`app-cardstack__card${isTop ? ' app-cardstack__card--top' : ''}${isTop && dragging ? ' app-cardstack__card--dragging' : ''}`}
                            style={style}
                            aria-hidden={!isTop || undefined}
                            inert={!isTop || undefined}
                            onPointerDown={isTop ? onPointerDown : undefined}
                            onPointerMove={isTop ? onPointerMove : undefined}
                            onPointerUp={isTop ? onPointerUp : undefined}
                            onPointerCancel={isTop ? onPointerCancel : undefined}
                            onClickCapture={isTop ? onClickCapture : undefined}
                            onDragStart={isTop ? (event) => event.preventDefault() : undefined}
                        >
                            <StreamTile
                                story={story}
                                variant="tall"
                                showWhyEverywhere={showWhyEverywhere}
                                tileRef={isTop ? tileRef : undefined}
                                onRecommend={onRecommend}
                            />
                        </div>
                    );
                })}
            </div>
            <div className="app-cardstack__nav">
                <Button icon="back" data-stack="previous" onClick={back} disabled={index === 0}>
                    {t.previous}
                </Button>
                <span className="meta ng-muted" aria-live="polite">
                    {t.position(Math.min(index + 1, stories.length), stories.length, !!hasMore)}
                </span>
                <Button data-stack="next" onClick={() => throwCard(1)} disabled={index >= stories.length}>
                    {t.next}
                </Button>
            </div>
        </section>
    );
}
