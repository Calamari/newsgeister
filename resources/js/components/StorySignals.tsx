import { useTexts } from '../lib/i18n';
import type { Signals } from '../types/sources';

const texts = {
    en: {
        notScored: 'Not scored yet',
        facts: 'Facts',
        hype: 'Hype',
        ai: 'AI',
        kinds: { rss: 'RSS', atom: 'Atom', page: 'Web page' } as Record<string, string>,
        // The keys of domain.SourceCategories (internal/domain/source.go).
        categories: {
            news: 'News',
            politics: 'Politics',
            business: 'Business',
            tech: 'Tech',
            science: 'Science',
            culture: 'Culture',
            sports: 'Sports',
            media: 'Media',
        } as Record<string, string>,
        noCategory: 'No category',
        fewReaders: 'A few readers',
        noReaders: 'No readers yet',
        readers: (n: number) => `${n} readers`,
    },
    de: {
        notScored: 'Noch nicht bewertet',
        facts: 'Fakten',
        hype: 'Hype',
        ai: 'KI',
        kinds: { rss: 'RSS', atom: 'Atom', page: 'Webseite' } as Record<string, string>,
        categories: {
            news: 'Nachrichten',
            politics: 'Politik',
            business: 'Wirtschaft',
            tech: 'Technik',
            science: 'Wissenschaft',
            culture: 'Kultur',
            sports: 'Sport',
            media: 'Medien',
        } as Record<string, string>,
        noCategory: 'Keine Kategorie',
        fewReaders: 'Ein paar Leser',
        noReaders: 'Noch keine Leser',
        readers: (n: number) => `${n} Leser`,
    },
};

const clamp = (n: number) => Math.max(0, Math.min(100, n));

interface Bar {
    key: 'facts' | 'hype' | 'ai';
    label: string;
    value: number | null;
    unsure?: boolean;
}

/**
 * Facts, Hype and AI as the design system's SignalBars draw them, for values
 * that may be missing: a story that is not scored yet shows one empty track
 * with "Not scored yet", a missing value "–", and an AI value given with too
 * little confidence "AI ?", all with empty tracks.
 */
export function StorySignals({ signals }: { signals: Signals }) {
    const t = useTexts(texts);
    if (signals.facts === null && signals.hype === null && signals.ai === null) {
        return (
            <div className="ng-signals caption">
                <div className="ng-signals__item">
                    {t.notScored}
                    <div className="ng-signals__track" />
                </div>
            </div>
        );
    }

    const bars: Bar[] = [
        { key: 'facts', label: t.facts, value: signals.facts },
        { key: 'hype', label: t.hype, value: signals.hype },
        { key: 'ai', label: t.ai, value: signals.ai, unsure: signals.aiUnsure },
    ];

    return (
        <div className="ng-signals caption">
            {bars.map((bar) => {
                const known = bar.value !== null && !bar.unsure;
                return (
                    <div key={bar.key} className="ng-signals__item">
                        {bar.label} {bar.unsure ? '?' : (bar.value ?? '–')}
                        <div className="ng-signals__track">
                            {known && (
                                <div
                                    className={`ng-signals__fill ng-signal--${bar.key}`}
                                    style={{ width: `${clamp(bar.value ?? 0)}%` }}
                                />
                            )}
                        </div>
                    </div>
                );
            })}
        </div>
    );
}

/**
 * Source texts in the page's language: average signals as one line
 * ("Facts 84 · Hype 14 · AI 6"), the type of a source as its chip reads
 * (RSS, Atom or Web page), its category and anonymous reader counts (the server sends
 * counts below five as fewReaders only).
 */
export function useSourceTexts() {
    const t = useTexts(texts);

    return {
        signalText: (signals: { facts: number | null; hype: number | null; ai: number | null }): string => {
            if (signals.facts === null && signals.hype === null && signals.ai === null) {
                return t.notScored;
            }

            return `${t.facts} ${signals.facts ?? '–'} · ${t.hype} ${signals.hype ?? '–'} · ${t.ai} ${signals.ai ?? '–'}`;
        },
        kindLabel: (kind: string): string => {
            return t.kinds[kind] ?? kind;
        },
        categoryLabel: (category: string): string => {
            return category === '' ? t.noCategory : (t.categories[category] ?? category);
        },
        categories: Object.entries(t.categories).map(([value, label]) => ({ value, label })),
        readersText: ({ readers, fewReaders }: { readers: number; fewReaders: boolean }): string => {
            if (fewReaders) {
                return t.fewReaders;
            }
            if (readers === 0) {
                return t.noReaders;
            }

            return t.readers(readers);
        },
    };
}
