import { Checkbox } from '@ds';

import { useTexts } from '../lib/i18n';

const texts = {
    en: {
        accept: 'I accept the',
        terms: 'terms',
        privacyBefore: 'How we handle your data is in the',
        privacy: 'privacy policy',
    },
    de: {
        accept: 'Ich akzeptiere die',
        terms: 'Nutzungsbedingungen',
        privacyBefore: 'Wie wir mit deinen Daten umgehen, steht in der',
        privacy: 'Datenschutzerklärung',
    },
};

/**
 * The required "I accept the terms" checkbox of every sign-up form, named
 * `terms`. The privacy policy is information, not something to agree to,
 * so it is linked below the box, outside its label, rather than accepted
 * with it (the box's accessible name is the terms sentence alone). Both links
 * open in a new tab, so the form keeps what was typed.
 */
export function TermsConsent({ error }: { error?: string }) {
    const t = useTexts(texts);

    return (
        <div className="app-stack app-stack--tight">
            <Checkbox
                name="terms"
                value="1"
                required
                aria-invalid={error ? true : undefined}
                label={
                    <>
                        {t.accept}{' '}
                        <a className="app-link app-underline" href="/terms" target="_blank" rel="noopener">
                            {t.terms}
                        </a>
                        .
                    </>
                }
            />
            <p className="meta ng-soft">
                {t.privacyBefore}{' '}
                <a className="app-link app-underline" href="/privacy" target="_blank" rel="noopener">
                    {t.privacy}
                </a>
                .
            </p>
            {error && (
                <p className="meta app-error" role="alert">
                    {error}
                </p>
            )}
        </div>
    );
}
