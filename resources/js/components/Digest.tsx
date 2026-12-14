import { Button, Card, Checkbox, SegmentedControl, SelectField } from '@ds';
import { router } from '@inertiajs/react';
import { useMemo, useState } from 'react';

import { useTexts } from '../lib/i18n';
import { CardHeading } from './Layout';

const texts = {
    en: {
        offerTitle: 'Want a digest?',
        offerText:
            'Get the most relevant news stories from your sources directly in your inbox. Change it or turn it off in Settings.',
        turnOn: 'Turn on',
        noThanks: 'No thanks',
        send: 'Send me The Digest',
        sendText: 'An email with your top new stories, in the order of your stream. No tracking pixel.',
        suppressed: (why: string) =>
            `We turned it off because your address didn't take it (${why}). Turn it on to try again.`,
        time: 'Time',
        timezone: 'Timezone',
        device: (zone: string) => `This device is in ${zone}.`,
        useIt: 'Use it',
        days: 'Days',
        everyDay: 'Every day',
        weekdays: 'Weekdays only',
        stories: 'Stories',
        next: (next: string, zone: string) => `Next one: ${next}, ${zone}.`,
        saveToSet: 'Save your changes to set the next one.',
        off: 'Off. Nothing is sent.',
    },
    de: {
        offerTitle: 'Möchtest du einen Digest?',
        offerText:
            'Die relevantesten Artikel aus deinen Quellen direkt in dein Postfach. Ändern oder abschalten kannst du das in den Einstellungen.',
        turnOn: 'Einschalten',
        noThanks: 'Nein danke',
        send: 'Schick mir den Digest',
        sendText:
            'Eine E-Mail mit deinen wichtigsten neuen Artikeln, in der Reihenfolge deines Streams. Ohne Tracking-Pixel.',
        suppressed: (why: string) =>
            `Wir haben ihn abgeschaltet, weil deine Adresse ihn nicht angenommen hat (${why === 'complaint' ? 'Beschwerde' : why === 'bounce' ? 'unzustellbar' : why}). Schalte ihn ein, um es noch einmal zu versuchen.`,
        time: 'Uhrzeit',
        timezone: 'Zeitzone',
        device: (zone: string) => `Dieses Gerät ist in ${zone}.`,
        useIt: 'Übernehmen',
        days: 'Tage',
        everyDay: 'Jeden Tag',
        weekdays: 'Nur werktags',
        stories: 'Artikel',
        next: (next: string, zone: string) => `Der nächste: ${next}, ${zone}.`,
        saveToSet: 'Speichere deine Änderungen, um den nächsten festzulegen.',
        off: 'Aus. Es wird nichts verschickt.',
    },
};

/** The browser's IANA timezone, such as Europe/Berlin; empty when it has none. */
export function browserTimezone(): string {
    try {
        return Intl.DateTimeFormat().resolvedOptions().timeZone ?? '';
    } catch {
        return '';
    }
}

/** Every IANA timezone the browser knows, with `current` in the list even when it doesn't. */
export function timezones(current: string): string[] {
    let all: string[] = [];
    try {
        all = Intl.supportedValuesOf('timeZone');
    } catch {
        all = ['UTC'];
    }
    if (!all.includes('UTC')) {
        all = ['UTC', ...all];
    }
    if (current && !all.includes(current)) {
        all = [current, ...all];
    }

    return all;
}

interface OfferProps {
    /** The times on offer, every half hour of the day. */
    times: string[];
    /** Called instead of answering the server, on the component page. */
    onAnswer?: (turnOn: boolean, time: string) => void;
}

const defaultTime = '07:00';

/**
 * The stream's one-time card that offers The Digest, with the time to pick
 * right there (07:00 to start with). "Turn on" starts it at that time in
 * the browser's timezone, "No thanks" says no; either answer puts the card
 * away for good.
 */
export function DigestOffer({ times, onAnswer }: OfferProps) {
    const t = useTexts(texts);
    const [sending, setSending] = useState(false);
    const [time, setTime] = useState(times.includes(defaultTime) ? defaultTime : (times[0] ?? defaultTime));
    const answer = (turnOn: boolean) => {
        if (onAnswer) {
            onAnswer(turnOn, time);
            return;
        }
        router.post(
            '/digest/offer',
            { turnOn, time, timezone: browserTimezone() },
            { preserveScroll: true, onStart: () => setSending(true), onFinish: () => setSending(false) },
        );
    };

    return (
        <Card padding="sm">
            <div className="app-stack app-stack--tight">
                <CardHeading>{t.offerTitle}</CardHeading>
                <p className="body ng-soft">{t.offerText}</p>
                <div className="app-fields">
                    <SelectField
                        label={t.time}
                        options={times.map((time) => ({ value: time, label: time }))}
                        value={time}
                        disabled={sending}
                        onChange={(event) => setTime(event.target.value)}
                    />
                </div>
                <div className="app-buttons">
                    <Button variant="primary" onClick={() => answer(true)} disabled={sending}>
                        {t.turnOn}
                    </Button>
                    <Button onClick={() => answer(false)} disabled={sending}>
                        {t.noThanks}
                    </Button>
                </div>
            </div>
        </Card>
    );
}

export interface DigestChoice {
    enabled: boolean;
    time: string;
    weekdaysOnly: boolean;
    stories: number;
    timezone: string;
}

interface FieldsProps {
    value: DigestChoice;
    onChange: (value: DigestChoice) => void;
    /** The times on offer, every half hour of the day. */
    times: string[];
    /** When the next one comes ("tomorrow at 07:00"), as the server last saved it; empty while off. */
    next: string;
    /** The timezone stored on the server; empty before the person answered. */
    savedTimezone: string;
    /** Why the app turned it off (a bounce, a complaint), empty if it didn't. */
    suppressed?: string;
    errors?: Partial<Record<'enabled' | 'time' | 'stories' | 'timezone', string>>;
}

const storyCounts = ['5', '7', '10'];

/**
 * The "The Digest" fields of Settings: on or off, the time, every day
 * or weekdays only, how many stories and the timezone (the browser's until
 * one is saved). It says when the next one comes as last saved.
 */
export function DigestFields({ value, onChange, times, next, savedTimezone, suppressed, errors = {} }: FieldsProps) {
    const t = useTexts(texts);
    const zones = useMemo(() => timezones(value.timezone), [value.timezone]);
    const browser = browserTimezone();
    const set = (patch: Partial<DigestChoice>) => onChange({ ...value, ...patch });

    return (
        <div className="app-stack">
            <Checkbox
                label={t.send}
                description={t.sendText}
                checked={value.enabled}
                onChange={(event) => set({ enabled: event.target.checked })}
            />
            {errors.enabled && (
                <p className="app-error meta" role="alert">
                    {errors.enabled}
                </p>
            )}
            {suppressed && !value.enabled && <p className="meta ng-muted">{t.suppressed(suppressed)}</p>}
            <div className="app-fields">
                <SelectField
                    label={t.time}
                    options={times.map((time) => ({ value: time, label: time }))}
                    value={value.time}
                    disabled={!value.enabled}
                    onChange={(event) => set({ time: event.target.value })}
                />
                {errors.time && (
                    <p className="app-error meta" role="alert">
                        {errors.time}
                    </p>
                )}
                <SelectField
                    label={t.timezone}
                    options={zones.map((zone) => ({ value: zone, label: zone.replaceAll('_', ' ') }))}
                    value={value.timezone}
                    disabled={!value.enabled}
                    onChange={(event) => set({ timezone: event.target.value })}
                />
                {errors.timezone && (
                    <p className="app-error meta" role="alert">
                        {errors.timezone}
                    </p>
                )}
                {browser && value.timezone !== browser && (
                    <p className="meta ng-muted">
                        {t.device(browser.replaceAll('_', ' '))}{' '}
                        <button
                            type="button"
                            className="app-textbutton meta app-underline"
                            onClick={() => set({ timezone: browser })}
                        >
                            {t.useIt}
                        </button>
                    </p>
                )}
            </div>
            <fieldset className="app-stack app-stack--tight app-switchable" disabled={!value.enabled}>
                <p className="label">{t.days}</p>
                <SegmentedControl
                    label={t.days}
                    value={value.weekdaysOnly ? 'weekdays' : 'daily'}
                    onChange={(days) => set({ weekdaysOnly: days === 'weekdays' })}
                    options={[
                        { value: 'daily', label: t.everyDay },
                        { value: 'weekdays', label: t.weekdays },
                    ]}
                />
            </fieldset>
            <fieldset className="app-stack app-stack--tight app-switchable" disabled={!value.enabled}>
                <p className="label">{t.stories}</p>
                <SegmentedControl
                    label={t.stories}
                    value={String(value.stories)}
                    onChange={(count) => set({ stories: Number(count) })}
                    options={storyCounts.map((count) => ({ value: count, label: count }))}
                />
                {errors.stories && (
                    <p className="app-error meta" role="alert">
                        {errors.stories}
                    </p>
                )}
            </fieldset>
            <p className="meta ng-muted">
                {next && savedTimezone
                    ? t.next(next, savedTimezone.replaceAll('_', ' '))
                    : value.enabled
                      ? t.saveToSet
                      : t.off}
            </p>
        </div>
    );
}
