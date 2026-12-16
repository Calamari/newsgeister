import { Button, PageHeader, SegmentedControl } from '@ds';
import { router } from '@inertiajs/react';
import { useCallback, useEffect, useState } from 'react';

import { DigestOffer } from '../../components/Digest';
import { EmptyState } from '../../components/EmptyState';
import { RecommendDialog } from '../../components/RecommendDialog';
import { StreamGrid, StreamList } from '../../components/StreamLayouts';
import { StreamStack } from '../../components/StreamStack';
import { StreamMosaic } from '../../components/StreamTile';
import { UserShell } from '../../components/UserShell';
import { useImpressions } from '../../lib/impressions';
import { useTexts } from '../../lib/i18n';
import type { Presentation, StreamBlock } from '../../types/stream';

const texts = {
    en: {
        emptyTitle: 'Your stream is empty',
        emptyText: 'Add a few sources and their new stories show up here, best matches first.',
        add: 'Add a source',
        browse: 'Browse the catalogue',
        nothingNew: 'Nothing new yet',
        nothingNewText:
            'None of your sources has a story from the last few days that passes your filters. New stories appear as they are read and scored. Your filters are in Settings.',
        title: 'Stream',
        subtitle: (unread: number, total: number, mosaic: boolean) =>
            `${unread} of ${total} unread · ${mosaic ? 'the bigger the tile, the stronger the match' : 'best matches first'}`,
        saved: 'Saved',
        shuffleLabel: (layout: number, of: number) => `Shuffle layout, layout ${layout} of ${of}`,
        shuffle: (layout: number, of: number) => `Shuffle layout · ${layout} of ${of}`,
        loading: 'Loading…',
        more: 'Show more',
        view: 'View',
        scroll: 'Scroll',
        cards: 'Cards',
    },
    de: {
        emptyTitle: 'Dein Stream ist leer',
        emptyText: 'Füge ein paar Quellen hinzu, dann erscheinen ihre neuen Artikel hier, die besten Treffer zuerst.',
        add: 'Quelle hinzufügen',
        browse: 'Katalog durchsuchen',
        nothingNew: 'Noch nichts Neues',
        nothingNewText:
            'Keine deiner Quellen hat aus den letzten Tagen einen Artikel, der deine Filter passiert. Neue Artikel erscheinen, sobald sie gelesen und bewertet sind. Deine Filter findest du in den Einstellungen.',
        title: 'Stream',
        subtitle: (unread: number, total: number, mosaic: boolean) =>
            `${unread} von ${total} ungelesen · ${mosaic ? 'je größer die Kachel, desto besser der Treffer' : 'die besten Treffer zuerst'}`,
        saved: 'Gemerkt',
        shuffleLabel: (layout: number, of: number) => `Layout wechseln, Layout ${layout} von ${of}`,
        shuffle: (layout: number, of: number) => `Layout wechseln · ${layout} von ${of}`,
        loading: 'Wird geladen…',
        more: 'Mehr anzeigen',
        view: 'Ansicht',
        scroll: 'Liste',
        cards: 'Karten',
    },
};

interface Props {
    blocks: StreamBlock[];
    page: number;
    hasMore: boolean;
    total: number;
    unread: number;
    /** Whether the person follows any source, paused or not. */
    hasSources: boolean;
    showWhyEverywhere: boolean;
    /** Whether to offer The Digest: once, until the person answers. */
    digestOffer?: boolean;
    /** The times the offer lets the person pick from. */
    digestTimes?: string[] | null;
    /** The style the plan allows: Mosaic, or on Paid the even grid or the compact list. */
    presentation: Presentation;
}

const LAYOUTS = 3;
const layoutKey = 'stream.layout';
const viewKey = 'stream.phoneView';
/**
 * Phones: below the design system's breakpoint (bundle.css), or a phone
 * turned sideways, which is often wider, so that turning it doesn't leave
 * the card stack.
 */
const phone = '(max-width: 720px), (max-height: 500px) and (pointer: coarse)';

type PhoneView = 'scroll' | 'cards';

/** Whether the screen is phone-sized, following rotation and resizing. */
function usePhone(): boolean {
    const [matches, setMatches] = useState(false);
    useEffect(() => {
        const query = window.matchMedia(phone);
        setMatches(query.matches);
        const onChange = () => setMatches(query.matches);
        query.addEventListener('change', onChange);

        return () => query.removeEventListener('change', onChange);
    }, []);

    return matches;
}

function Empty({ hasSources }: { hasSources: boolean }) {
    const t = useTexts(texts);
    if (!hasSources) {
        return (
            <EmptyState
                title={t.emptyTitle}
                text={t.emptyText}
                actions={
                    <>
                        <Button variant="primary" icon="plus" href="/sources/add">
                            {t.add}
                        </Button>
                        <Button href="/sources/catalogue">{t.browse}</Button>
                    </>
                }
            />
        );
    }

    return <EmptyState title={t.nothingNew} text={t.nothingNewText} />;
}

export default function Index({
    blocks,
    page,
    hasMore,
    total,
    unread,
    hasSources,
    showWhyEverywhere,
    digestOffer,
    digestTimes,
    presentation,
}: Props) {
    const t = useTexts(texts);
    const mosaic = presentation === 'mosaic';
    const [layout, setLayout] = useState(0);
    const [loading, setLoading] = useState(false);
    const [recommending, setRecommending] = useState<number | null>(null);
    const [phoneView, setPhoneView] = useState<PhoneView>('scroll');
    const isPhone = usePhone();
    const cards = isPhone && phoneView === 'cards' && blocks.length > 0;
    const observe = useImpressions();

    useEffect(() => {
        setLayout(Number(window.localStorage.getItem(layoutKey)) % LAYOUTS || 0);
        setPhoneView(window.localStorage.getItem(viewKey) === 'cards' ? 'cards' : 'scroll');
    }, []);

    const choosePhoneView = (view: string) => {
        const next: PhoneView = view === 'cards' ? 'cards' : 'scroll';
        setPhoneView(next);
        window.localStorage.setItem(viewKey, next);
    };

    const shuffle = () => {
        const next = (layout + 1) % LAYOUTS;
        setLayout(next);
        window.localStorage.setItem(layoutKey, String(next));
    };
    const showMore = useCallback(() => {
        router.reload({
            data: { page: page + 1 },
            only: ['blocks', 'page', 'hasMore'],
            preserveUrl: true,
            onStart: () => setLoading(true),
            onFinish: () => setLoading(false),
        });
    }, [page]);
    const stories = blocks.flatMap((block) => block.stories);

    return (
        <UserShell title={t.title} area="stream">
            <PageHeader
                title={t.title}
                subtitle={total > 0 ? t.subtitle(unread, total, mosaic && !isPhone) : undefined}
                actions={
                    <div className="app-buttons">
                        <Button icon="save" href="/saved">
                            {t.saved}
                        </Button>
                        {total > 0 && mosaic && !cards && (
                            <Button icon="shuffle" onClick={shuffle} aria-label={t.shuffleLabel(layout + 1, LAYOUTS)}>
                                {t.shuffle(layout + 1, LAYOUTS)}
                            </Button>
                        )}
                    </div>
                }
            />
            {digestOffer && digestTimes && <DigestOffer times={digestTimes} />}
            {isPhone && blocks.length > 0 && (
                <div className="app-stack-switch">
                    <SegmentedControl
                        label={t.view}
                        options={[
                            { value: 'scroll', label: t.scroll },
                            { value: 'cards', label: t.cards },
                        ]}
                        value={phoneView}
                        onChange={choosePhoneView}
                    />
                </div>
            )}
            {blocks.length === 0 ? (
                <Empty hasSources={hasSources} />
            ) : cards ? (
                <StreamStack
                    stories={stories}
                    hasMore={hasMore}
                    loading={loading}
                    onMore={showMore}
                    showWhyEverywhere={showWhyEverywhere}
                    tileRef={observe}
                    onRecommend={setRecommending}
                />
            ) : presentation === 'grid' ? (
                <StreamGrid
                    stories={stories}
                    showWhyEverywhere={showWhyEverywhere}
                    tileRef={observe}
                    onRecommend={setRecommending}
                />
            ) : presentation === 'list' ? (
                <StreamList
                    stories={stories}
                    leads={blocks.flatMap((block) => (block.stories.length > 0 ? [block.stories[0].id] : []))}
                    showWhyEverywhere={showWhyEverywhere}
                    tileRef={observe}
                    onRecommend={setRecommending}
                />
            ) : (
                blocks.map((block, i) => (
                    <StreamMosaic
                        key={block.page}
                        stories={block.stories}
                        layout={(layout + i) % LAYOUTS}
                        showWhyEverywhere={showWhyEverywhere}
                        tileRef={observe}
                        onRecommend={setRecommending}
                    />
                ))
            )}
            {hasMore && !cards && (
                <div className="app-more">
                    <Button onClick={showMore} disabled={loading}>
                        {loading ? t.loading : t.more}
                    </Button>
                </div>
            )}
            <RecommendDialog itemId={recommending} onClose={() => setRecommending(null)} />
        </UserShell>
    );
}
