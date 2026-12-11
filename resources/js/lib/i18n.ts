import { usePage } from '@inertiajs/react';

/** The languages of the guest pages; the server picks one from the locale cookie or Accept-Language. */
export type Locale = 'en' | 'de';

/**
 * The pages written in the request's language; every other page is English.
 * The same list as Bilingual in legal/legal.go, which sets <html lang> on a
 * full page load.
 */
export const bilingualPages = [
    'Auth/ChooseHandle',
    'Auth/ForgotPassword',
    'Auth/Login',
    'Auth/Register',
    'Auth/ResetPassword',
    'Auth/VerifyEmail',
    'Contact/Show',
    'DigestUnsubscribes/Show',
    'Error',
    'Invites/Show',
    'Legal/Show',
    'OptOuts/Show',
    'Reports/New',
    'Reports/Objection',
    'Welcome',
];

/** The language a page is written in, for <html lang>. */
export function pageLang(component: string, locale: unknown): Locale {
    return locale === 'de' && bilingualPages.includes(component) ? 'de' : 'en';
}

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
    'Give your email address, so we can answer.': 'Gib deine E-Mail-Adresse an, damit wir antworten können.',
    "The contact form isn't set up: LEGAL_EMAIL is not set.":
        'Das Kontaktformular ist nicht eingerichtet: LEGAL_EMAIL fehlt.',
};

const patterns: [RegExp, string][] = [
    [/^The (.+) field is required\.$/, 'Bitte ausfüllen.'],
    [/^The (.+) field must be a valid email address\.$/, 'Bitte gib eine gültige E-Mail-Adresse ein.'],
    [/^The (.+) field must be at least (\d+) characters\.$/, 'Mindestens $2 Zeichen.'],
    [/^Too many attempts\. Try again in (\d+) seconds\.$/, 'Zu viele Versuche. Versuch es in $1 Sekunden noch einmal.'],
    [
        /^You sent a lot of messages\. Try again in (\d+) seconds\.$/,
        'Du hast viele Nachrichten geschickt. Versuch es in $1 Sekunden noch einmal.',
    ],
    [/^The (.+) field must not be greater than (\d+) characters\.$/, 'Höchstens $2 Zeichen.'],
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
