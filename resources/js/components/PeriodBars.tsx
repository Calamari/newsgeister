import { useState } from 'react';

export interface PeriodBar {
    /** The first day of the week or month, YYYY-MM-DD. */
    start: string;
    arrived: number;
    read: number;
}

interface Props {
    bars: PeriodBar[];
    unit: 'week' | 'month';
}

function barLabel(start: string, unit: 'week' | 'month'): string {
    const d = new Date(`${start}T00:00:00Z`);
    return unit === 'month'
        ? d.toLocaleDateString('en-GB', { month: 'short', year: 'numeric', timeZone: 'UTC' })
        : `From ${d.toLocaleDateString('en-GB', { day: 'numeric', month: 'short', timeZone: 'UTC' })}`;
}

/**
 * The design system's DailyBars, drawn with its own classes, for weeks or
 * months: DailyBars always says "in N days", which is wrong for longer
 * periods. Arrived is the total, read the part inside it.
 */
export function PeriodBars({ bars, unit }: Props) {
    const [hover, setHover] = useState(-1);
    const max = Math.max(1, ...bars.map((b) => b.arrived));
    const arrived = bars.reduce((s, b) => s + b.arrived, 0);
    const read = bars.reduce((s, b) => s + b.read, 0);
    const units = bars.length === 1 ? unit : `${unit}s`;
    const line = (b: PeriodBar) => `${barLabel(b.start, unit)}: ${b.arrived} arrived, ${b.read} read`;

    return (
        <div className="ng-daily">
            <p className="meta ng-muted" aria-live="polite">
                {hover >= 0
                    ? line(bars[hover])
                    : `${arrived} arrived and ${read} read in ${bars.length} ${units}. Point at a ${unit} for its numbers.`}
            </p>
            <div className="ng-legend caption">
                <span>
                    <i className="ng-legend__key ng-legend__key--context" />
                    Arrived
                </span>
                <span>
                    <i className="ng-legend__key ng-legend__key--part" />
                    Read
                </span>
            </div>
            <div className="ng-daily__plot">
                {bars.map((b, i) => (
                    <button
                        key={b.start}
                        type="button"
                        className="ng-daily__col caption"
                        aria-label={line(b)}
                        onMouseEnter={() => setHover(i)}
                        onFocus={() => setHover(i)}
                        onMouseLeave={() => setHover(-1)}
                        onBlur={() => setHover(-1)}
                    >
                        <span>{b.arrived}</span>
                        <span
                            className="ng-daily__total"
                            style={{ height: `${Math.round((b.arrived / max) * 140)}px` }}
                        >
                            <span
                                className="ng-daily__part"
                                style={{ height: `${b.arrived ? (b.read / b.arrived) * 100 : 0}%` }}
                            />
                        </span>
                    </button>
                ))}
            </div>
            <div className="ng-daily__axis caption">
                {bars.map((b) => (
                    <span key={b.start}>
                        {barLabel(b.start, unit)}
                        <br />
                        <b>{b.read} read</b>
                    </span>
                ))}
            </div>
        </div>
    );
}
