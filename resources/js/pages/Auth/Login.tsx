import { Button, Card, Checkbox, PageHeader } from '@ds';
import { Form } from '@inertiajs/react';

import { GuestShell } from '../../components/GuestShell';
import { SocialButtons } from '../../components/SocialButtons';
import { TextLink } from '../../components/TextLink';
import { useTexts } from '../../lib/i18n';
import type { SocialProvider } from '../../types/app';
import { TextInput } from '../../components/TextInput';

interface Props {
    socialProviders: SocialProvider[];
}

const texts = {
    en: {
        title: 'Sign in',
        heading: 'Sign in to NewsGeister',
        email: 'Email',
        password: 'Password',
        remember: 'Keep me signed in',
        forgot: 'Forgot your password?',
        newHere: 'New here?',
        create: 'Create an account',
    },
    de: {
        title: 'Anmelden',
        heading: 'Bei NewsGeister anmelden',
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

    return (
        <GuestShell title={t.title} auth>
            <PageHeader title={t.heading} />
            <Card>
                <Form action="/login" method="post" resetOnError={['password']}>
                    {({ errors, processing }) => (
                        <div className="app-stack">
                            <TextInput
                                label={t.email}
                                name="email"
                                type="email"
                                autoComplete="email"
                                required
                                error={errors.email}
                            />
                            <TextInput
                                label={t.password}
                                name="password"
                                type="password"
                                autoComplete="current-password"
                                required
                                aside={
                                    <span className="meta">
                                        <TextLink href="/forgot-password">{t.forgot}</TextLink>
                                    </span>
                                }
                                error={errors.password}
                            />
                            <Checkbox label={t.remember} name="remember" value="1" />
                            <div>
                                <Button type="submit" variant="primary" disabled={processing}>
                                    {t.title}
                                </Button>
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
