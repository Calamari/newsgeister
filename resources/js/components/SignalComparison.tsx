import { useTexts } from '../lib/i18n';

const clamp = (n: number) => Math.max(0, Math.min(100, n));

const texts = {
    en: {
        names: { facts: 'Facts', hype: 'Hype', ai: 'AI' },
        read: 'you read',
        arrivals: 'all arrivals',
    },
    de: {
        names: { facts: 'Fakten', hype: 'Hype', ai: 'KI' },
        read: 'du liest',
        arrivals: 'alle eingetroffenen',
    },
};

export interface ComparisonRow {
    signal: 'facts' | 'hype' | 'ai';
    /** What you read, 1 to 100. */
    value: number;
    /** All arrivals, 1 to 100: the tick on the track. */
    reference: number;
}

/**
 * The design system's SignalCompare without the limit handles, drawn with its
 * own classes, because SignalCompare writes the signal names in English
 * only: each signal's average of what you read as a bar, all arrivals as a
 * tick.
 */
export function SignalComparison({ rows }: { rows: ComparisonRow[] }) {
    const t = useTexts(texts);

    return (
        <div className="ng-compare">
            {rows.map((r) => {
                const name = t.names[r.signal];
                const line = `${t.read} ${r.value} · ${t.arrivals} ${r.reference}`;

                return (
                    <div key={r.signal} className="ng-compare__row" title={`${name}: ${line}`}>
                        <div className="ng-compare__head table">
                            <span className="body-strong">{name}</span>
                            <span className="ng-soft">{line}</span>
                        </div>
                        <div className="ng-compare__track">
                            <div
                                className={`ng-compare__fill ng-signal--${r.signal}`}
                                style={{ width: `${clamp(r.value)}%` }}
                            />
                            <div className="ng-compare__tick" style={{ left: `${clamp(r.reference)}%` }} />
                        </div>
                    </div>
                );
            })}
        </div>
    );
}
