import { Button, Card, PageHeader } from '@ds';
import { Form } from '@inertiajs/react';

import { GuestShell } from '../../components/GuestShell';
import { HandleField } from '../../components/HandleField';
import { TermsConsent } from '../../components/TermsConsent';
import { useServerMessage, useTexts } from '../../lib/i18n';

interface Props {
    provider: string;
    suggestion: string;
}

const texts = {
    en: {
        title: 'Choose a handle',
        intro: (provider: string) =>
            `${provider} confirmed your email. One more step: the handle is how other people will see you. Your email is never shown.`,
        handle: 'Handle',
        handleHint: '3 to 30 letters, digits or _. This is how others see you.',
        submit: 'Create my account',
    },
    de: {
        title: 'Handle wählen',
        intro: (provider: string) =>
            `${provider} hat deine E-Mail-Adresse bestätigt. Noch ein Schritt: Unter dem Handle sehen dich andere. Deine E-Mail-Adresse wird nie gezeigt.`,
        handle: 'Handle',
        handleHint: '3 bis 30 Buchstaben, Ziffern oder _. So sehen dich andere.',
        submit: 'Konto anlegen',
    },
};

export default function ChooseHandle({ provider, suggestion }: Props) {
    const t = useTexts(texts);
    const message = useServerMessage();

    return (
        <GuestShell title={t.title}>
            <PageHeader title={t.title} />
            <Card>
                <Form action="/signup/handle" method="post">
                    {({ errors, processing }) => (
                        <div className="app-stack">
                            <p className="body ng-soft">{t.intro(provider)}</p>
                            <HandleField
                                initial={suggestion}
                                error={message(errors.handle)}
                                label={t.handle}
                                hint={t.handleHint}
                            />
                            <TermsConsent error={message(errors.terms)} />
                            <div>
                                <Button type="submit" variant="primary" disabled={processing}>
                                    {t.submit}
                                </Button>
                            </div>
                        </div>
                    )}
                </Form>
            </Card>
        </GuestShell>
    );
}
