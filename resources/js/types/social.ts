import type { Signals } from './sources';
import type { StreamStory } from './stream';

/** The minimal public face of a story: what a stranger or a signed-out visitor sees. */
export interface PublicStory {
    id: number;
    title: string;
    source: string;
    url: string;
    publishedAt: string;
    signals: Signals;
}

export interface SocialComment {
    id: number;
    who: string;
    body: string;
    /** Hidden by NewsGeister after a report. */
    removed: boolean;
    at: string;
    canDelete: boolean;
    canReport: boolean;
}

/** A recommendation with only what the viewer may see of it. */
export interface RecommendationCard {
    id: number;
    from: string;
    note: string;
    noteRemoved: boolean;
    public: boolean;
    at: string;
    unread: boolean;
    mine: boolean;
    /** The full tile, for friends, recipients and the owner. */
    story: StreamStory | null;
    /** The public face, for everyone else. */
    item: PublicStory | null;
    /** Left out when the viewer may not read the comments. */
    comments?: SocialComment[];
    canComment: boolean;
    canReport: boolean;
}

export interface Friend {
    id: number;
    handle: string;
    recommendations: number;
    latestTitle: string;
    latestAt: string | null;
}

export interface Person {
    id: number;
    handle: string;
    since: string;
}

export interface SearchResult {
    handle: string;
    publicRecommendations: number;
    /** My side of a friendship with them. */
    state: '' | 'friends' | 'requested' | 'asked';
}

export interface InviteLink {
    id: number;
    createdAt: string;
    expiresAt: string;
}

/** What the recommend dialog asks the server before it opens. */
export interface RecommendOptions {
    title: string;
    friends: string[];
    paid: boolean;
    /** Back on the free plan with "only these people" as the default: the dialog says again that new ones are public. */
    wasPrivate: boolean;
    defaultPublic: boolean;
    maxEmails: number;
    maxNote: number;
}
