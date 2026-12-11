import { Button } from '@ds';

import type { Friend } from '../types/social';
import { HandleAvatar } from './HandleAvatar';
import { storyTime } from './StreamTile';

/**
 * A friend as the Friends page shows them: the handle, how many of their
 * recommendations you can see and the latest one, and their page. It
 * replaces the design system's FriendCard, whose reading activity is gone
 * (friends see recommendations, never reading).
 */
export function FriendTile({ friend }: { friend: Friend }) {
    const count = friend.recommendations === 1 ? '1 recommendation' : `${friend.recommendations} recommendations`;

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
                        <span className="ng-friend__lead">Latest: </span>
                        {friend.latestTitle}
                        {friend.latestAt && ` · ${storyTime(friend.latestAt)}`}
                    </>
                ) : (
                    'Nothing recommended yet.'
                )}
            </div>
            <Button size="sm" href={`/@${friend.handle}/recommends`}>
                See @{friend.handle}'s recommendations
            </Button>
        </div>
    );
}
