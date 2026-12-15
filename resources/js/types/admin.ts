export type Health = 'ok' | 'failing' | 'paused' | 'layout_changed';

export type ItemState =
    | 'discovered'
    | 'fetched'
    | 'extracted'
    | 'enriched'
    | 'ready'
    | 'failed'
    | 'duplicate'
    | 'skipped'
    | 'expanded';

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
    /** The source's entries are newsletter issues that expanders turn into their linked articles. */
    isDigest: boolean;
    itemsExpanded: number;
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

export type ExpanderHealth = 'ok' | 'failing' | 'empty';

export interface ExpanderSummary {
    id: number;
    name: string;
    urlPattern: string;
    sourceIds: number[];
    sources: string[];
    input: 'page' | 'entry';
    allowSameSite: boolean;
    activeVersionId: number | null;
    health: ExpanderHealth;
    consecutiveFailures: number;
    lastError: string;
    lastRunAt: string | null;
    createdAt: string;
    /** What the last runs kept, newest first. */
    kept: number[];
}

export interface ExpanderVersion {
    id: number;
    expanderId: number;
    script: string;
    note: string;
    origin: 'admin' | 'assistant';
    keepsFewer: boolean;
    triedAt: string | null;
    createdBy: string;
    createdAt: string;
}

export interface DroppedLink {
    url: string;
    title: string;
    reason?: string;
}

export interface ExpansionRun {
    id: number;
    itemId: number;
    itemTitle: string;
    itemUrl: string;
    itemState: ItemState;
    sourceId: number;
    sourceTitle: string;
    expanderId: number | null;
    expander: string;
    versionId: number | null;
    outcome: 'expanded' | 'failed' | 'empty';
    kept: number;
    newItems: number;
    dropped: DroppedLink[];
    error: string;
    steps: number;
    durationMs: number;
    ranAt: string;
}

export interface ExpandedLink {
    id: number;
    title: string;
    url: string;
    state: ItemState;
    section: string;
    position: number;
}

export interface StoredPage {
    itemId: number;
    sourceId: number;
    sourceTitle: string;
    title: string;
    url: string;
    fetchedUrl: string;
    state: ItemState;
    fetchedAt: string | null;
    createdAt: string;
    error: string;
    tdmReserved: boolean;
}

export interface DryLink {
    url: string;
    title: string;
    teaser?: string;
    section?: string;
    reason?: string;
    known?: boolean;
}

export interface DryRun {
    versionId?: number;
    itemId?: number;
    url: string;
    title: string;
    kept: DryLink[];
    dropped: DryLink[];
    steps: number;
    durationMs: number;
    output: string[];
    error?: string;
}

export interface ExpanderDraft {
    id: number;
    expanderId: number;
    kind: 'write' | 'adapt';
    instruction: string;
    itemIds: number[];
    baseVersionId: number | null;
    status: 'pending' | 'done' | 'failed';
    versionId: number | null;
    rounds: number;
    error: string;
    requestedBy: string;
    createdAt: string;
    updatedAt: string;
}

export interface SourceOption {
    id: number;
    title: string;
    isDigest: boolean;
}
