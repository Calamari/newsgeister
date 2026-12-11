import { usePage } from '@inertiajs/react';

/** The languages of the guest pages; the server picks one from the locale cookie or Accept-Language. */
export type Locale = 'en' | 'de';

/** The request's language, as the server chose it. */
export function useLocale(): Locale {
    return usePage().props.locale === 'de' ? 'de' : 'en';
}

/** A page's texts in the request's language: `const t = useTexts({ en: {...}, de: {...} })`. */
export function useTexts<T>(texts: Record<Locale, T>): T {
    return texts[useLocale()];
}

/**
 * German for the server's messages that guest forms show (the framework's
 * validation messages are English). Unknown messages stay as they are.
 */
const serverMessages: Record<string, string> = {
    'These credentials do not match our records.': 'Diese Zugangsdaten passen zu keinem Konto.',
    'This handle is taken.': 'Dieser Handle ist vergeben.',
    'This password reset token is invalid.': 'Dieser Link zum Zurücksetzen gilt nicht mehr.',
    'Please accept the terms to create an account.':
        'Bitte akzeptiere die Nutzungsbedingungen, um ein Konto anzulegen.',
};

const patterns: [RegExp, string][] = [
    [/^The (.+) field is required\.$/, 'Bitte ausfüllen.'],
    [/^The (.+) field must be a valid email address\.$/, 'Bitte gib eine gültige E-Mail-Adresse ein.'],
    [/^The (.+) field must be at least (\d+) characters\.$/, 'Mindestens $2 Zeichen.'],
    [/^Too many attempts\. Try again in (\d+) seconds\.$/, 'Zu viele Versuche. Versuch es in $1 Sekunden noch einmal.'],
];

/** The server's message in the request's language. */
export function useServerMessage(): (message: string | undefined) => string | undefined {
    const locale = useLocale();

    return (message) => {
        if (message === undefined || locale === 'en') {
            return message;
        }
        if (serverMessages[message]) {
            return serverMessages[message];
        }
        for (const [pattern, german] of patterns) {
            if (pattern.test(message)) {
                return message.replace(pattern, german);
            }
        }

        return message;
    };
}
