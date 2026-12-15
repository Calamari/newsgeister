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
    category: string;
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
    /** The admin's switch for the source's pictures. */
    showImages: boolean;
    /** The window's items with a stored picture, and with one that couldn't be used. */
    imagesReady: number;
    imagesFailed: number;
    /** People subscribed who read it, and those who paused it. Exact: admins only. */
    readers: number;
    pausedReaders: number;
    /** All the source's failed items, also those older than the window: what Retry failed runs again. */
    failedItems: number;
}

export interface ItemSummary {
    id: number;
    title: string;
    url: string;
    state: ItemState;
    publishedAt: string | null;
    createdAt: string;
    /** When the item last changed: for a failed item, when it failed. */
    updatedAt: string;
    readingMinutes: number;
    duplicateOf: number | null;
    error: string;
    tdmReserved: boolean;
    /** "enrichment" when the item's enrichment failed; empty when it failed earlier (fetch, extract). */
    failedStep: string;
}

/** A page of a paginated list, as the server's pagination sends it. */
export interface Paginated<T> {
    data: T[];
    total: number;
    current_page: number;
    last_page: number;
    prev_page_url: string | null;
    next_page_url: string | null;
}
