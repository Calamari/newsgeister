import { useLocale } from './i18n';
import type { Locale } from './i18n';

const units: [Intl.RelativeTimeFormatUnit, number][] = [
    ['day', 86400],
    ['hour', 3600],
    ['minute', 60],
    ['second', 1],
];

/** The BCP 47 tag dates and numbers are written with. */
export const localeTag: Record<Locale, string> = { en: 'en-GB', de: 'de-DE' };

/** Dates, times and numbers in one language. */
export function formatter(locale: Locale) {
    const tag = localeTag[locale];
    const relative = new Intl.RelativeTimeFormat(tag, { numeric: 'auto' });

    return {
        /** "3 minutes ago" / "vor 3 Minuten", relative to the server's `now`. */
        fromNow: (time: string | null, now: string): string => {
            if (!time) {
                return '–';
            }
            const seconds = Math.round((Date.parse(time) - Date.parse(now)) / 1000);
            for (const [unit, size] of units) {
                if (Math.abs(seconds) >= size || unit === 'second') {
                    return relative.format(Math.round(seconds / size), unit);
                }
            }

            return '–';
        },

        /** "45 min" / "6 h" for an interval in seconds. */
        duration: (seconds: number): string => {
            if (!seconds) {
                return '–';
            }
            if (seconds < 3600) {
                return `${Math.round(seconds / 60)} min`;
            }

            return `${(Math.round((seconds / 3600) * 10) / 10).toLocaleString(tag)} h`;
        },

        /** "1,070" / "1.070"; with digits, always that many after the point ("2.0" / "2,0"). */
        number: (n: number, digits?: number): string => {
            return n.toLocaleString(tag, {
                minimumFractionDigits: digits,
                maximumFractionDigits: digits,
            });
        },

        /** "1 source" / "1,070 items": the count with the noun's singular or plural. */
        count: (n: number, one: string, many: string): string => {
            return `${n.toLocaleString(tag)} ${n === 1 ? one : many}`;
        },

        /** A date or time in the language's order and words. */
        date: (iso: string | Date, options?: Intl.DateTimeFormatOptions): string => {
            return (typeof iso === 'string' ? new Date(iso) : iso).toLocaleDateString(tag, options);
        },

        /** A date with its time. */
        dateTime: (iso: string | Date, options?: Intl.DateTimeFormatOptions): string => {
            return (typeof iso === 'string' ? new Date(iso) : iso).toLocaleString(tag, options);
        },

        /** A time of day. */
        time: (iso: string | Date, options?: Intl.DateTimeFormatOptions): string => {
            return (typeof iso === 'string' ? new Date(iso) : iso).toLocaleTimeString(tag, options);
        },

        /** "$1.23" / "1,23 $": an amount in US dollars (what the AI providers bill). */
        dollars: (amount: number, digits = 2): string => {
            return new Intl.NumberFormat(tag, {
                style: 'currency',
                currency: 'USD',
                minimumFractionDigits: digits,
                maximumFractionDigits: digits,
            }).format(amount);
        },

        /** "12%" / "12 %": a share between 0 and 1. */
        percent: (share: number, digits = 0): string => {
            return new Intl.NumberFormat(tag, {
                style: 'percent',
                maximumFractionDigits: digits,
            }).format(share);
        },

        /** "€9.00" / "9,00 €". */
        euros: (cents: number): string => {
            return new Intl.NumberFormat(tag, {
                style: 'currency',
                currency: 'EUR',
            }).format(cents / 100);
        },
    };
}

/** The formatter for the page's language. */
export function useFormat() {
    return formatter(useLocale());
}
