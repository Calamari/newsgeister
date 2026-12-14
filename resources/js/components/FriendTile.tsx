import { Button } from '@ds';

import { useLocale, useTexts } from '../lib/i18n';
import type { Friend } from '../types/social';
import { HandleAvatar } from './HandleAvatar';
import { storyTime } from './StreamTile';

const texts = {
    en: {
        count: (n: number) => (n === 1 ? '1 recommendation' : `${n} recommendations`),
        latest: 'Latest: ',
        nothing: 'Nothing recommended yet.',
        see: (handle: string) => `See @${handle}'s recommendations`,
    },
    de: {
        count: (n: number) => (n === 1 ? '1 Empfehlung' : `${n} Empfehlungen`),
        latest: 'Zuletzt: ',
        nothing: 'Noch nichts empfohlen.',
        see: (handle: string) => `Empfehlungen von @${handle} ansehen`,
    },
};

/**
 * A friend as the Friends page shows them: the handle, how many of their
 * recommendations you can see and the latest one, and their page. It
 * replaces the design system's FriendCard, whose reading activity is gone
 * (friends see recommendations, never reading).
 */
export function FriendTile({ friend }: { friend: Friend }) {
    const t = useTexts(texts);
    const locale = useLocale();
    const count = t.count(friend.recommendations);

    return (
        <div className="ng-card ng-friend">
            <div className="ng-friend__head">
                <HandleAvatar handle={friend.handle} />
                <div>
                    <div className="ng-friend__handle tile-title-sm">@{friend.handle}</div>
                    <div className="meta ng-muted">{count}</div>
                </div>
            </div>
            <div className="meta ng-muted app-break">
                {friend.latestTitle ? (
                    <>
                        <span className="ng-friend__lead">{t.latest}</span>
                        {friend.latestTitle}
                        {friend.latestAt && ` · ${storyTime(friend.latestAt, locale)}`}
                    </>
                ) : (
                    t.nothing
                )}
            </div>
            <Button size="sm" href={`/@${friend.handle}/recommends`}>
                {t.see(friend.handle)}
            </Button>
        </div>
    );
}
