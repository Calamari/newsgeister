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
import type { Presentation, StreamBlock } from '../../types/stream';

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
    if (!hasSources) {
        return (
            <Card>
                <CardHeading>Your stream is empty</CardHeading>
                <p className="body ng-soft">
                    Add a few sources and their new stories show up here, best matches first.
                </p>
                <div className="app-buttons">
                    <Button variant="primary" icon="plus" href="/sources/add">
                        Add a source
                    </Button>
                    <Button href="/sources?tab=catalogue">Browse the catalogue</Button>
                </div>
            </Card>
        );
    }

    return (
        <Card>
            <CardHeading>Nothing new yet</CardHeading>
            <p className="body ng-soft">
                None of your sources has a story from the last few days that passes your filters. New stories appear as
                they are read and scored. Your filters are in Settings.
            </p>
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
        <UserShell title="Stream" area="stream">
            <PageHeader
                title="Stream"
                subtitle={
                    total > 0
                        ? `${unread} of ${total} unread · ${mosaic ? 'the bigger the tile, the stronger the match' : 'best matches first'}`
                        : undefined
                }
                actions={
                    <div className="app-buttons">
                        <Button icon="save" href="/saved">
                            Saved
                        </Button>
                        {total > 0 && mosaic && (
                            <Button
                                icon="shuffle"
                                onClick={shuffle}
                                aria-label={`Shuffle layout, layout ${layout + 1} of ${LAYOUTS}`}
                            >
                                Shuffle layout · {layout + 1} of {LAYOUTS}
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
                        {loading ? 'Loading…' : 'Show more'}
                    </Button>
                </div>
            )}
            <RecommendDialog itemId={recommending} onClose={() => setRecommending(null)} />
        </UserShell>
    );
}
