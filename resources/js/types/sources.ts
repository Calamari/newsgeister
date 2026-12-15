import type { Health } from './admin';

/** A story's signals, 1–100; null where not scored (yet). */
export interface Signals {
    facts: number | null;
    hype: number | null;
    ai: number | null;
    /** The AI value is too uncertain to act on: shown as "AI ?". */
    aiUnsure: boolean;
}

export interface AvgSignals {
    items: number;
    facts: number | null;
    hype: number | null;
    ai: number | null;
}

export interface SourceRow {
    id: number;
    title: string;
    url: string;
    siteUrl: string;
    kind: 'rss' | 'atom' | 'page';
    /** What the source is about (news, tech, …); '' without one. */
    category: string;
    health: Health;
    storiesPerWeek: number;
    signals: AvgSignals;
    readers: number;
    fewReaders: boolean;
    subscribed: boolean;
    paused: boolean;
    mode: '' | 'filter' | 'strong_only';
    topics: string[];
}

export interface StreamLimits {
    facts_min: number;
    hype_max: number;
    ai_max: number;
}
