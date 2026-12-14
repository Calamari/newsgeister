import { usePage } from '@inertiajs/react';

/** The languages of the screens; the server picks one from the locale cookie or Accept-Language. */
export type Locale = 'en' | 'de';

/**
 * The screens that are English only: the local dev pages (the component
 * library and the Mosaic preview). Every other page is written in the request's language.
 * The same list as EnglishOnly in legal/legal.go, which sets <html lang> on
 * a full page load.
 */
export const englishOnly = ['Dev/'];

/** The language a page is written in, for <html lang>. */
export function pageLang(component: string, locale: unknown): Locale {
    return locale === 'de' && !englishOnly.some((prefix) => component.startsWith(prefix)) ? 'de' : 'en';
}

/** The request's language, as the server chose it, also below an English-only page (for the footer). */
export function useRequestLocale(): Locale {
    return usePage().props.locale === 'de' ? 'de' : 'en';
}

/** The language of the page being shown: the request's, or English on an English-only page. */
export function useLocale(): Locale {
    const page = usePage();

    return pageLang(page.component, page.props.locale);
}

/**
 * A component's texts in the page's language: `const t = useTexts(texts)`
 * with `const texts = { en: {...}, de: {...} }`. German must have exactly
 * English's keys and types, so a missing translation fails `npm run types:check`.
 */
export function useTexts<T>(texts: { en: T; de: NoInfer<T> }): T {
    return texts[useLocale()];
}
