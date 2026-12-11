import { Button, Card, PageHeader } from '@ds';
import { Head, router } from '@inertiajs/react';
import { useState } from 'react';
import type { ReactNode } from 'react';

import { GuestShell } from '../../components/GuestShell';
import { CardHeading } from '../../components/Layout';
import { RecommendationCard } from '../../components/RecommendationCard';
import { RecommendDialog } from '../../components/RecommendDialog';
import { ReportDialog } from '../../components/ReportDialog';
import { UserShell } from '../../components/UserShell';
import type { RecommendationCard as Rec } from '../../types/social';

interface Props {
    handle: string;
    cards: Rec[];
    page: number;
    more: boolean;
    publicCount: number;
    self: boolean;
    friends: boolean;
    signedIn: boolean;
    /** The viewer blocked this person (they may unblock). */
    blocking: boolean;
    /** A block either way: the page shows as it does signed out. */
    hidden: boolean;
}

/**
 * A person's page of recommendations, /@handle/recommends. Signed out and
 * for strangers: their public recommendations with the public face of each
 * story. Friends and recipients see the full tile and the comments. Across
 * a block, the page as someone signed out sees it. Never indexed.
 */
export default function Show({
    handle,
    cards,
    page,
    more,
    publicCount,
    self,
    friends,
    signedIn,
    blocking,
    hidden,
}: Props) {
    const [reporting, setReporting] = useState<{ recommendationId: number; commentId?: number } | null>(null);
    const [recommending, setRecommending] = useState<number | null>(null);
    const title = `@${handle} recommends`;
    const go = (to: number) =>
        router.get(`/@${handle}/recommends`, to > 1 ? { page: to } : {}, { preserveScroll: false });

    const subtitle = self
        ? 'Your page. Everyone sees your public recommendations here; the others only the people you sent them to.'
        : `${publicCount === 1 ? '1 public recommendation' : `${publicCount} public recommendations`}${friends ? ' · you are friends' : ''}`;

    const content: ReactNode = (
        <>
            <Head>
                <meta name="robots" content="noindex, nofollow" />
            </Head>
            <PageHeader
                title={title}
                subtitle={subtitle}
                actions={
                    signedIn && blocking ? (
                        <Button onClick={() => router.delete(`/blocks/${handle}`, { preserveScroll: true })}>
                            Unblock
                        </Button>
                    ) : signedIn && !self ? (
                        <div className="app-buttons">
                            {friends ? (
                                <Button
                                    onClick={() => {
                                        if (window.confirm(`End your friendship with @${handle}?`)) {
                                            router.delete(`/friends/${handle}`, { preserveScroll: true });
                                        }
                                    }}
                                >
                                    Unfriend
                                </Button>
                            ) : (
                                <Button
                                    icon="plus"
                                    onClick={() =>
                                        router.post('/friend-requests', { handle }, { preserveScroll: true })
                                    }
                                >
                                    Add friend
                                </Button>
                            )}
                            <Button
                                onClick={() => {
                                    if (window.confirm(`Block @${handle}? You won't see each other on NewsGeister.`)) {
                                        router.post('/blocks', { handle });
                                    }
                                }}
                            >
                                Block
                            </Button>
                        </div>
                    ) : undefined
                }
            />
            {cards.length === 0 ? (
                <Card>
                    <CardHeading>Nothing here yet</CardHeading>
                    <p className="body ng-soft">
                        {self
                            ? 'Recommend a story from your stream and it shows up here.'
                            : `@${handle} hasn't recommended anything you can see.`}
                    </p>
                </Card>
            ) : (
                cards.map((rec) => (
                    <RecommendationCard
                        key={rec.id}
                        rec={rec}
                        context="page"
                        onReport={setReporting}
                        onRecommend={signedIn && !hidden ? setRecommending : undefined}
                    />
                ))
            )}
            {(page > 1 || more) && (
                <div className="app-more app-buttons">
                    {page > 1 && <Button onClick={() => go(page - 1)}>Newer</Button>}
                    {more && <Button onClick={() => go(page + 1)}>Older</Button>}
                </div>
            )}
            {!signedIn && (
                <p className="meta ng-muted">
                    NewsGeister is a calm news reader that ranks stories by facts, not hype. Friends share
                    recommendations, never what they read.
                </p>
            )}
            <ReportDialog target={reporting} onClose={() => setReporting(null)} />
            {signedIn && !hidden && <RecommendDialog itemId={recommending} onClose={() => setRecommending(null)} />}
        </>
    );

    if (!signedIn) {
        return (
            <GuestShell title={title} wide>
                <div className="app-stack">{content}</div>
            </GuestShell>
        );
    }

    return (
        <UserShell title={title} area="friends">
            {content}
        </UserShell>
    );
}
