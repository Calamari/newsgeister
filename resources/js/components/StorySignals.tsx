import type { Signals } from '../types/sources';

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
    if (signals.facts === null && signals.hype === null && signals.ai === null) {
        return (
            <div className="ng-signals caption">
                <div className="ng-signals__item">
                    Not scored yet
                    <div className="ng-signals__track" />
                </div>
            </div>
        );
    }

    const bars: Bar[] = [
        { key: 'facts', label: 'Facts', value: signals.facts },
        { key: 'hype', label: 'Hype', value: signals.hype },
        { key: 'ai', label: 'AI', value: signals.ai, unsure: signals.aiUnsure },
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

/** Average signals as one line of text, e.g. "Facts 84 · Hype 14 · AI 6". */
export function signalText(signals: { facts: number | null; hype: number | null; ai: number | null }): string {
    if (signals.facts === null && signals.hype === null && signals.ai === null) {
        return 'Not scored yet';
    }

    return `Facts ${signals.facts ?? '–'} · Hype ${signals.hype ?? '–'} · AI ${signals.ai ?? '–'}`;
}

const kinds: Record<string, string> = { rss: 'RSS', atom: 'Atom', page: 'Web page' };

/** The type of a source as its chip reads: RSS, Atom or Web page. */
export function kindLabel(kind: string): string {
    return kinds[kind] ?? kind;
}

/** Anonymous reader counts: the server sends counts below five as fewReaders only. */
export function readersText({ readers, fewReaders }: { readers: number; fewReaders: boolean }): string {
    if (fewReaders) {
        return 'A few readers';
    }
    if (readers === 0) {
        return 'No readers yet';
    }

    return `${readers} readers`;
}
