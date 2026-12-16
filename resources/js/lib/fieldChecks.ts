import { useTexts } from './i18n';

const texts = {
    en: {
        email: 'This doesn’t look like an email address.',
        password: (min: number) => `At least ${min} characters.`,
    },
    de: {
        email: 'Das sieht nicht nach einer E-Mail-Adresse aus.',
        password: (min: number) => `Mindestens ${min} Zeichen.`,
    },
};

const emailShape = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;
const passwordMin = 8;

/**
 * Checks a form can run while someone types, for TextInput's `check`. They
 * mirror the server's rules loosely: the server still decides.
 */
export function useFieldChecks() {
    const t = useTexts(texts);

    return {
        email: (value: string) => (emailShape.test(value.trim()) ? undefined : t.email),
        password: (value: string) => (Array.from(value).length >= passwordMin ? undefined : t.password(passwordMin)),
    };
}
