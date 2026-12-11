export type Health = 'ok' | 'failing' | 'paused' | 'layout_changed';

export type ItemState =
    | 'discovered'
    | 'fetched'
    | 'extracted'
    | 'enriched'
    | 'ready'
    | 'failed'
    | 'duplicate'
    | 'skipped';

export interface SourceSummary {
    id: number;
    title: string;
    url: string;
    siteUrl: string;
    kind: string;
    language: string;
    health: Health;
    lastFetchedAt: string | null;
    lastError: string;
    nextFetchAt: string | null;
    fetchIntervalSeconds: number;
    consecutiveFailures: number;
    /** Items created in the window (windowDays) and in the last 24 h; the
     * state counts below cover the window too. */
    itemsInWindow: number;
    itemsLast24h: number;
    itemsReady: number;
    itemsFailed: number;
    itemsDuplicate: number;
    /** Items without article text, on the page or in the feed: not failures. */
    itemsSkipped: number;
    itemsPending: number;
    /** When an item was first found with a text and data mining reservation
     * (ADR 0009): its items keep title, link and excerpt only. */
    tdmReservedAt: string | null;
    tdmPolicy: string;
    itemsReserved: number;
}

export interface ItemSummary {
    id: number;
    title: string;
    url: string;
    state: ItemState;
    publishedAt: string | null;
    createdAt: string;
    readingMinutes: number;
    duplicateOf: number | null;
    error: string;
    tdmReserved: boolean;
}
