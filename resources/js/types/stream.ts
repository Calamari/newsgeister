import type { Signals } from './sources';

/** A story as its stream tile shows it. */
export interface StreamStory {
    id: number;
    source: string;
    title: string;
    publishedAt: string;
    readingMinutes: number | null;
    /** The article's og:image; empty for the generated cover. */
    image: string;
    /** The "what" line: a summary, or an excerpt while there is none. */
    what: string;
    /** summary: in the reader's language; original: in the article's language while a translation is on its way; excerpt: the article's opening. */
    whatKind: 'summary' | 'original' | 'excerpt';
    type: string;
    labels: string[];
    signals: Signals;
    saved: boolean;
    /** 1 liked, -1 disliked, 0 neither. */
    vote: number;
    language: string;
    /** Why the story has its place; empty in the Saved view. */
    why: string;
    /** Opened, or shown in an earlier visit. */
    read: boolean;
}

/** One Mosaic block of up to seven stories, best first. */
export interface StreamBlock {
    page: number;
    stories: StreamStory[];
}

/** How the stream lays out its stories: Mosaic on every plan, the even grid and the compact list on Paid. */
export type Presentation = 'mosaic' | 'grid' | 'list';
