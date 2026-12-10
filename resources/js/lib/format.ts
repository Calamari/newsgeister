const units: [Intl.RelativeTimeFormatUnit, number][] = [
    ['day', 86400],
    ['hour', 3600],
    ['minute', 60],
    ['second', 1],
];

const relative = new Intl.RelativeTimeFormat('en', { numeric: 'auto' });

/** "3 minutes ago" / "in 2 hours", relative to the server's `now`. */
export function fromNow(time: string | null, now: string): string {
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
}

/** "45 min" / "6 h" for an interval in seconds. */
export function duration(seconds: number): string {
    if (!seconds) {
        return '–';
    }
    if (seconds < 3600) {
        return `${Math.round(seconds / 60)} min`;
    }

    return `${Math.round((seconds / 3600) * 10) / 10} h`;
}

/** "1 source" / "1,070 items". */
export function count(n: number, noun: string): string {
    return `${n.toLocaleString('en')} ${noun}${n === 1 ? '' : 's'}`;
}
