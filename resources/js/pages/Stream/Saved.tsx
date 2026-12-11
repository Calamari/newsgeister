import { Button, Card, PageHeader } from '@ds';
import { router } from '@inertiajs/react';
import { useState } from 'react';

import { CardHeading } from '../../components/Layout';
import { RecommendDialog } from '../../components/RecommendDialog';
import { StreamMosaic } from '../../components/StreamTile';
import { UserShell } from '../../components/UserShell';
import type { StreamBlock } from '../../types/stream';

interface Props {
    blocks: StreamBlock[];
    page: number;
    hasMore: boolean;
    total: number;
}

export default function Saved({ blocks, page, hasMore, total }: Props) {
    const [loading, setLoading] = useState(false);
    const [recommending, setRecommending] = useState<number | null>(null);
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
        <UserShell title="Saved" area="stream">
            <PageHeader
                title="Saved"
                subtitle={
                    total > 0
                        ? `${total === 1 ? '1 story' : `${total.toLocaleString('en')} stories`} · last saved first`
                        : undefined
                }
                actions={
                    <Button icon="back" href="/stream">
                        Stream
                    </Button>
                }
            />
            {blocks.length === 0 ? (
                <Card>
                    <CardHeading>Nothing saved yet</CardHeading>
                    <p className="body ng-soft">
                        Save a story in your stream with its bookmark button and it waits here until you take it out.
                    </p>
                </Card>
            ) : (
                blocks.map((block, i) => (
                    <StreamMosaic
                        key={block.page}
                        stories={block.stories}
                        layout={i % 3}
                        showWhyEverywhere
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
