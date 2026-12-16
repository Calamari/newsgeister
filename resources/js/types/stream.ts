import type { Signals } from './sources';

/** A story as its stream tile shows it. */
export interface StreamStory {
    id: number;
    /** The source's name; for an article a digest linked, the article's own site. */
    source: string;
    /** The digest that linked the article (“via TLDR Tech”). */
    via?: string;
    title: string;
    publishedAt: string;
    readingMinutes: number | null;
    /** Our copy of the article's picture (/img/…), widest size; empty for the generated cover. */
    image: string;
    /** The sizes of our copy for srcset, e.g. "/img/…-480.webp 480w, /img/…-960.webp 960w"; empty without a picture. */
    imageSrcset: string;
    /** The "what" line: a summary, or an excerpt while there is none. */
    what: string;
    /** summary: our summary; excerpt: the article's opening while there is none. Both are in the article's language. */
    whatKind: 'summary' | 'excerpt';
    /** The language of `what`: the article's, or "en" for the summary of an article whose language is unknown. */
    whatLanguage: string;
    type: string;
    labels: string[];
    /** The labels' titles in the reader's language, in the order of `labels`. */
    labelTitles: string[];
    signals: Signals;
    saved: boolean;
    /** 1 liked, -1 disliked, 0 neither. */
    vote: number;
    /** The article's language, and so its title's, summary's and excerpt's; empty when unknown. */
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
