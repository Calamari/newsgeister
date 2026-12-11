import { Button, Card, Checkbox, PageHeader, TextField } from '@ds';
import { Form } from '@inertiajs/react';

import { GuestShell } from '../../components/GuestShell';
import { SocialButtons } from '../../components/SocialButtons';
import { TextLink } from '../../components/TextLink';
import { useServerMessage, useTexts } from '../../lib/i18n';
import type { SocialProvider } from '../../types/app';

interface Props {
    socialProviders: SocialProvider[];
}

const texts = {
    en: {
        title: 'Sign in',
        email: 'Email',
        password: 'Password',
        remember: 'Keep me signed in',
        forgot: 'Forgot your password?',
        newHere: 'New here?',
        create: 'Create an account',
    },
    de: {
        title: 'Anmelden',
        email: 'E-Mail',
        password: 'Passwort',
        remember: 'Angemeldet bleiben',
        forgot: 'Passwort vergessen?',
        newHere: 'Neu hier?',
        create: 'Konto anlegen',
    },
};

export default function Login({ socialProviders }: Props) {
    const t = useTexts(texts);
    const message = useServerMessage();

    return (
        <GuestShell title={t.title}>
            <PageHeader title={t.title} />
            <Card>
                <Form action="/login" method="post" resetOnError={['password']}>
                    {({ errors, processing }) => (
                        <div className="app-stack">
                            <TextField
                                label={t.email}
                                name="email"
                                type="email"
                                autoComplete="email"
                                required
                                hint={message(errors.email)}
                            />
                            <TextField
                                label={t.password}
                                name="password"
                                type="password"
                                autoComplete="current-password"
                                required
                                hint={message(errors.password)}
                            />
                            <Checkbox label={t.remember} name="remember" value="1" />
                            <div className="app-buttons">
                                <Button type="submit" variant="primary" disabled={processing}>
                                    {t.title}
                                </Button>
                                <TextLink href="/forgot-password">{t.forgot}</TextLink>
                            </div>
                        </div>
                    )}
                </Form>
            </Card>
            <SocialButtons providers={socialProviders} />
            <p className="body ng-muted">
                {t.newHere} <TextLink href="/register">{t.create}</TextLink>.
            </p>
        </GuestShell>
    );
}
