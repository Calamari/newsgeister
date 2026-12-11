import { Button, Card, PageHeader } from '@ds';
import { Form } from '@inertiajs/react';

import { GuestShell } from '../../components/GuestShell';
import { TextLink } from '../../components/TextLink';
import { useServerMessage, useTexts } from '../../lib/i18n';
import { TextInput } from '../../components/TextInput';

const texts = {
    en: {
        title: 'Reset your password',
        intro: 'Enter the email of your account and we’ll send you a link to choose a new password.',
        email: 'Email',
        submit: 'Send the link',
        remembered: 'Remembered it?',
        signIn: 'Sign in',
    },
    de: {
        title: 'Passwort zurücksetzen',
        intro: 'Gib die E-Mail-Adresse deines Kontos ein, und wir schicken dir einen Link für ein neues Passwort.',
        email: 'E-Mail',
        submit: 'Link senden',
        remembered: 'Doch wieder eingefallen?',
        signIn: 'Anmelden',
    },
};

export default function ForgotPassword() {
    const t = useTexts(texts);
    const message = useServerMessage();

    return (
        <GuestShell title={t.title}>
            <PageHeader title={t.title} />
            <Card>
                <Form action="/forgot-password" method="post">
                    {({ errors, processing }) => (
                        <div className="app-stack">
                            <p className="body ng-soft">{t.intro}</p>
                            <TextInput
                                label={t.email}
                                name="email"
                                type="email"
                                autoComplete="email"
                                required
                                error={message(errors.email)}
                            />
                            <div>
                                <Button type="submit" variant="primary" disabled={processing}>
                                    {t.submit}
                                </Button>
                            </div>
                        </div>
                    )}
                </Form>
            </Card>
            <p className="body ng-muted">
                {t.remembered} <TextLink href="/login">{t.signIn}</TextLink>.
            </p>
        </GuestShell>
    );
}
