import { useState } from 'react';

import { localeTag } from '../lib/format';
import { useLocale, useTexts } from '../lib/i18n';
import type { Locale } from '../lib/i18n';

const texts = {
    en: {
        arrived: 'Arrived',
        read: 'Read',
        from: 'From',
        line: (label: string, arrived: number, read: number) => `${label}: ${arrived} arrived, ${read} read`,
        sum: (arrived: number, read: number, n: number, unit: Unit) =>
            `${arrived} arrived and ${read} read in ${n} ${n === 1 ? unit : `${unit}s`}. Point at a ${unit} for its numbers.`,
        readCount: (n: number) => `${n} read`,
    },
    de: {
        arrived: 'Eingetroffen',
        read: 'Gelesen',
        from: 'Ab',
        line: (label: string, arrived: number, read: number) => `${label}: ${arrived} eingetroffen, ${read} gelesen`,
        sum: (arrived: number, read: number, n: number, unit: Unit) =>
            `${arrived} eingetroffen und ${read} gelesen in ${n} ${
                {
                    day: n === 1 ? 'Tag' : 'Tagen',
                    week: n === 1 ? 'Woche' : 'Wochen',
                    month: n === 1 ? 'Monat' : 'Monaten',
                }[unit]
            }. Zeig auf ${{ day: 'einen Tag', week: 'eine Woche', month: 'einen Monat' }[unit]}, um die Zahlen zu sehen.`,
        readCount: (n: number) => `${n} gelesen`,
    },
};

export interface PeriodBar {
    /** The day, or the first day of the week or month, YYYY-MM-DD. */
    start: string;
    arrived: number;
    read: number;
}

export type Unit = 'day' | 'week' | 'month';

/** The words of the chart: the legend, a bar's line and the sum, for other counts than arrived and read. */
export interface PeriodWords {
    total: string;
    part: string;
    line: (label: string, total: number, part: number) => string;
    sum: (total: number, part: number, n: number, unit: Unit) => string;
    partCount: (n: number) => string;
}

interface Props {
    bars: PeriodBar[];
    unit: Unit;
    words?: PeriodWords;
}

function barLabel(start: string, unit: Unit, locale: Locale, many: boolean): string {
    const d = new Date(`${start}T00:00:00Z`);
    const tag = localeTag[locale];
    if (unit === 'day') {
        return d.toLocaleDateString(
            tag,
            many ? { day: 'numeric', month: 'numeric', timeZone: 'UTC' } : { weekday: 'short', timeZone: 'UTC' },
        );
    }
    return unit === 'month'
        ? d.toLocaleDateString(tag, { month: 'short', year: 'numeric', timeZone: 'UTC' })
        : `${texts[locale].from} ${d.toLocaleDateString(tag, { day: 'numeric', month: 'short', timeZone: 'UTC' })}`;
}

/**
 * The design system's DailyBars, drawn with its own classes, for days, weeks
 * or months: DailyBars always says "in N days", which is wrong for longer
 * periods, and its sentence is English only. Arrived is the total, read the
 * part inside it.
 */
export function PeriodBars({ bars, unit, words }: Props) {
    const own = useTexts(texts);
    const t: PeriodWords = words ?? {
        total: own.arrived,
        part: own.read,
        line: own.line,
        sum: own.sum,
        partCount: own.readCount,
    };
    const many = bars.length > 7;
    const locale = useLocale();
    const [hover, setHover] = useState(-1);
    const max = Math.max(1, ...bars.map((b) => b.arrived));
    const arrived = bars.reduce((s, b) => s + b.arrived, 0);
    const read = bars.reduce((s, b) => s + b.read, 0);
    const line = (b: PeriodBar) => t.line(barLabel(b.start, unit, locale, many), b.arrived, b.read);

    return (
        <div className="ng-daily">
            <p className="meta ng-muted" aria-live="polite">
                {hover >= 0 ? line(bars[hover]) : t.sum(arrived, read, bars.length, unit)}
            </p>
            <div className="ng-legend caption">
                <span>
                    <i className="ng-legend__key ng-legend__key--context" />
                    {t.total}
                </span>
                <span>
                    <i className="ng-legend__key ng-legend__key--part" />
                    {t.part}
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
                        {barLabel(b.start, unit, locale, many)}
                        <br />
                        <b>{t.partCount(b.read)}</b>
                    </span>
                ))}
            </div>
        </div>
    );
}
