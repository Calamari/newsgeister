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
import { useTexts } from '../../lib/i18n';
import type { RecommendationCard as Rec } from '../../types/social';

const texts = {
    en: {
        title: (handle: string) => `@${handle} recommends`,
        self: 'Your page. Everyone sees your public recommendations here; the others only the people you sent them to.',
        count: (n: number) => (n === 1 ? '1 public recommendation' : `${n} public recommendations`),
        friends: ' · you are friends',
        unblock: 'Unblock',
        confirmUnfriend: (handle: string) => `End your friendship with @${handle}?`,
        unfriend: 'Unfriend',
        add: 'Add friend',
        confirmBlock: (handle: string) => `Block @${handle}? You won't see each other on NewsGeister.`,
        block: 'Block',
        empty: 'Nothing here yet',
        emptySelf: 'Recommend a story from your stream and it shows up here.',
        emptyOther: (handle: string) => `@${handle} hasn't recommended anything you can see.`,
        newer: 'Newer',
        older: 'Older',
        about: 'NewsGeister is a calm news reader that ranks stories by facts, not hype. Friends share recommendations, never what they read.',
    },
    de: {
        title: (handle: string) => `@${handle} empfiehlt`,
        self: 'Deine Seite. Deine öffentlichen Empfehlungen sieht hier jeder; die anderen nur die Menschen, an die du sie geschickt hast.',
        count: (n: number) => (n === 1 ? '1 öffentliche Empfehlung' : `${n} öffentliche Empfehlungen`),
        friends: ' · ihr seid befreundet',
        unblock: 'Blockierung aufheben',
        confirmUnfriend: (handle: string) => `Die Freundschaft mit @${handle} beenden?`,
        unfriend: 'Freundschaft beenden',
        add: 'Als Freund hinzufügen',
        confirmBlock: (handle: string) => `@${handle} blockieren? Ihr seht einander dann nicht mehr auf NewsGeister.`,
        block: 'Blockieren',
        empty: 'Hier ist noch nichts',
        emptySelf: 'Empfiehl einen Artikel aus deinem Stream, dann erscheint er hier.',
        emptyOther: (handle: string) => `@${handle} hat noch nichts empfohlen, was du sehen kannst.`,
        newer: 'Neuere',
        older: 'Ältere',
        about: 'NewsGeister ist ein ruhiger Nachrichtenleser, der Artikel nach Fakten statt nach Hype sortiert. Freunde teilen Empfehlungen, nie, was sie lesen.',
    },
};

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
    const t = useTexts(texts);
    const [reporting, setReporting] = useState<{ recommendationId: number; commentId?: number } | null>(null);
    const [recommending, setRecommending] = useState<number | null>(null);
    const title = t.title(handle);
    const go = (to: number) =>
        router.get(`/@${handle}/recommends`, to > 1 ? { page: to } : {}, { preserveScroll: false });

    const subtitle = self ? t.self : `${t.count(publicCount)}${friends ? t.friends : ''}`;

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
                            {t.unblock}
                        </Button>
                    ) : signedIn && !self ? (
                        <div className="app-buttons">
                            {friends ? (
                                <Button
                                    onClick={() => {
                                        if (window.confirm(t.confirmUnfriend(handle))) {
                                            router.delete(`/friends/${handle}`, { preserveScroll: true });
                                        }
                                    }}
                                >
                                    {t.unfriend}
                                </Button>
                            ) : (
                                <Button
                                    icon="plus"
                                    onClick={() =>
                                        router.post('/friend-requests', { handle }, { preserveScroll: true })
                                    }
                                >
                                    {t.add}
                                </Button>
                            )}
                            <Button
                                onClick={() => {
                                    if (window.confirm(t.confirmBlock(handle))) {
                                        router.post('/blocks', { handle });
                                    }
                                }}
                            >
                                {t.block}
                            </Button>
                        </div>
                    ) : undefined
                }
            />
            {cards.length === 0 ? (
                <Card>
                    <CardHeading>{t.empty}</CardHeading>
                    <p className="body ng-soft">{self ? t.emptySelf : t.emptyOther(handle)}</p>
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
                    {page > 1 && <Button onClick={() => go(page - 1)}>{t.newer}</Button>}
                    {more && <Button onClick={() => go(page + 1)}>{t.older}</Button>}
                </div>
            )}
            {!signedIn && <p className="meta ng-muted">{t.about}</p>}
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
