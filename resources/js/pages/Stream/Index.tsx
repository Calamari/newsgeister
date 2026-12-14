import { Button, Card, PageHeader } from '@ds';
import { router } from '@inertiajs/react';
import { useEffect, useState } from 'react';

import { DigestOffer } from '../../components/Digest';
import { CardHeading } from '../../components/Layout';
import { RecommendDialog } from '../../components/RecommendDialog';
import { StreamGrid, StreamList } from '../../components/StreamLayouts';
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

function Empty({ hasSources }: { hasSources: boolean }) {
    const t = useTexts(texts);
    if (!hasSources) {
        return (
            <Card>
                <CardHeading>{t.emptyTitle}</CardHeading>
                <p className="body ng-soft">{t.emptyText}</p>
                <div className="app-buttons">
                    <Button variant="primary" icon="plus" href="/sources/add">
                        {t.add}
                    </Button>
                    <Button href="/sources?tab=catalogue">{t.browse}</Button>
                </div>
            </Card>
        );
    }

    return (
        <Card>
            <CardHeading>{t.nothingNew}</CardHeading>
            <p className="body ng-soft">{t.nothingNewText}</p>
        </Card>
    );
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
    const observe = useImpressions();

    useEffect(() => {
        setLayout(Number(window.localStorage.getItem(layoutKey)) % LAYOUTS || 0);
    }, []);

    const shuffle = () => {
        const next = (layout + 1) % LAYOUTS;
        setLayout(next);
        window.localStorage.setItem(layoutKey, String(next));
    };
    const showMore = () => {
        router.reload({
            data: { page: page + 1 },
            only: ['blocks', 'page', 'hasMore'],
            preserveUrl: true,
            onStart: () => setLoading(true),
            onFinish: () => setLoading(false),
        });
    };

    return (
        <UserShell title={t.title} area="stream">
            <PageHeader
                title={t.title}
                subtitle={total > 0 ? t.subtitle(unread, total, mosaic) : undefined}
                actions={
                    <div className="app-buttons">
                        <Button icon="save" href="/saved">
                            {t.saved}
                        </Button>
                        {total > 0 && mosaic && (
                            <Button icon="shuffle" onClick={shuffle} aria-label={t.shuffleLabel(layout + 1, LAYOUTS)}>
                                {t.shuffle(layout + 1, LAYOUTS)}
                            </Button>
                        )}
                    </div>
                }
            />
            {digestOffer && digestTimes && <DigestOffer times={digestTimes} />}
            {blocks.length === 0 ? (
                <Empty hasSources={hasSources} />
            ) : presentation === 'grid' ? (
                <StreamGrid
                    stories={blocks.flatMap((block) => block.stories)}
                    showWhyEverywhere={showWhyEverywhere}
                    tileRef={observe}
                    onRecommend={setRecommending}
                />
            ) : presentation === 'list' ? (
                <StreamList
                    stories={blocks.flatMap((block) => block.stories)}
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
            {hasMore && (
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
