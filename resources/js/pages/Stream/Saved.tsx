import { Button, Card, PageHeader } from '@ds';
import { router } from '@inertiajs/react';
import { useState } from 'react';

import { CardHeading } from '../../components/Layout';
import { RecommendDialog } from '../../components/RecommendDialog';
import { StreamMosaic } from '../../components/StreamTile';
import { UserShell } from '../../components/UserShell';
import { useFormat } from '../../lib/format';
import { useTexts } from '../../lib/i18n';
import type { StreamBlock } from '../../types/stream';

const texts = {
    en: {
        title: 'Saved',
        count: (n: number, formatted: string) => `${n === 1 ? '1 story' : `${formatted} stories`} · last saved first`,
        stream: 'Stream',
        empty: 'Nothing saved yet',
        emptyText: 'Save a story in your stream with its bookmark button and it waits here until you take it out.',
        loading: 'Loading…',
        more: 'Show more',
    },
    de: {
        title: 'Gemerkt',
        count: (n: number, formatted: string) =>
            `${n === 1 ? '1 Artikel' : `${formatted} Artikel`} · zuletzt gemerkte zuerst`,
        stream: 'Stream',
        empty: 'Noch nichts gemerkt',
        emptyText:
            'Merk dir einen Artikel in deinem Stream mit dem Lesezeichen-Knopf, dann wartet er hier, bis du ihn herausnimmst.',
        loading: 'Wird geladen…',
        more: 'Mehr anzeigen',
    },
};

interface Props {
    blocks: StreamBlock[];
    page: number;
    hasMore: boolean;
    total: number;
}

export default function Saved({ blocks, page, hasMore, total }: Props) {
    const t = useTexts(texts);
    const format = useFormat();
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
        <UserShell title={t.title} area="stream">
            <PageHeader
                title={t.title}
                subtitle={total > 0 ? t.count(total, format.number(total)) : undefined}
                actions={
                    <Button icon="back" href="/stream">
                        {t.stream}
                    </Button>
                }
            />
            {blocks.length === 0 ? (
                <Card>
                    <CardHeading>{t.empty}</CardHeading>
                    <p className="body ng-soft">{t.emptyText}</p>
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
                        {loading ? t.loading : t.more}
                    </Button>
                </div>
            )}
            <RecommendDialog itemId={recommending} onClose={() => setRecommending(null)} />
        </UserShell>
    );
}
