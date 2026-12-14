import { Link, usePage } from '@inertiajs/react';

import { useRequestLocale, useTexts } from '../lib/i18n';
import type { Locale } from '../lib/i18n';

const texts = {
    en: {
        impressum: 'Legal notice',
        privacy: 'Privacy',
        terms: 'Terms',
        report: 'Report content',
        language: 'Language',
    },
    de: {
        impressum: 'Impressum',
        privacy: 'Datenschutz',
        terms: 'Nutzungsbedingungen',
        report: 'Inhalt melden',
        language: 'Sprache',
    },
};

const languages: { locale: Locale; label: string }[] = [
    { locale: 'en', label: 'English' },
    { locale: 'de', label: 'Deutsch' },
];

/** Switches the guest pages between English and German; the choice is kept in the `locale` cookie. */
export function LanguageSwitch() {
    const locale = useRequestLocale();
    const t = useTexts(texts);

    return (
        <span className="app-footer__group" role="group" aria-label={t.language}>
            {languages.map((language) =>
                language.locale === locale ? (
                    <span
                        key={language.locale}
                        className="app-footer__current"
                        aria-current="true"
                        lang={language.locale}
                    >
                        {language.label}
                    </span>
                ) : (
                    <Link
                        key={language.locale}
                        className="app-link"
                        href="/locale"
                        method="post"
                        as="button"
                        data={{ locale: language.locale }}
                        preserveScroll
                        lang={language.locale}
                    >
                        {language.label}
                    </Link>
                ),
            )}
        </span>
    );
}

/** The links every page ends with: the legal pages, the report form and the language switch. */
export function Footer() {
    const t = useTexts(texts);
    const locale = useRequestLocale();
    const { url } = usePage();

    // In the request's language, also below an English page.
    return (
        <footer className="app-footer meta" lang={locale}>
            <nav className="app-footer__group" aria-label={t.impressum}>
                <Link className="app-link" href="/impressum">
                    {t.impressum}
                </Link>
                <Link className="app-link" href="/privacy">
                    {t.privacy}
                </Link>
                <Link className="app-link" href="/terms">
                    {t.terms}
                </Link>
                <Link className="app-link" href={reportLink(url)}>
                    {t.report}
                </Link>
            </nav>
            <LanguageSwitch />
        </footer>
    );
}

/** The notice form, with the page it was opened from as the location (not for the form itself). */
function reportLink(url: string): string {
    if (url.startsWith('/reports/')) {
        return '/reports/new';
    }
    const location = typeof window !== 'undefined' ? window.location.origin + url : url;

    return `/reports/new?location=${encodeURIComponent(location)}`;
}
