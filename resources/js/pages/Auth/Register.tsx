import { Button, Card, PageHeader } from '@ds';
import { Form } from '@inertiajs/react';

import { GuestShell } from '../../components/GuestShell';
import { HandleField } from '../../components/HandleField';
import { Notice } from '../../components/Notice';
import { SocialButtons } from '../../components/SocialButtons';
import { TermsConsent } from '../../components/TermsConsent';
import { TextLink } from '../../components/TextLink';
import { useFieldChecks } from '../../lib/fieldChecks';
import { useTexts } from '../../lib/i18n';
import type { SocialProvider } from '../../types/app';
import { TextInput } from '../../components/TextInput';

interface Props {
    open: boolean;
    socialProviders: SocialProvider[];
}

const texts = {
    en: {
        title: 'Sign up',
        heading: 'Create your account',
        closed: 'Sign-ups are closed right now. Please come back later.',
        have: 'Already have an account?',
        signIn: 'Sign in',
        email: 'Email',
        emailHint: 'Never shown to other people. We send a link to confirm it.',
        password: 'Password',
        passwordHint: 'At least 8 characters.',
        handle: 'Handle',
        handleHint: '3 to 30 letters, digits or _. This is how others see you.',
        submit: 'Sign up',
    },
    de: {
        title: 'Registrieren',
        heading: 'Konto anlegen',
        closed: 'Neue Anmeldungen sind gerade geschlossen. Bitte schau später wieder vorbei.',
        have: 'Schon ein Konto?',
        signIn: 'Anmelden',
        email: 'E-Mail',
        emailHint: 'Wird niemandem gezeigt. Wir schicken einen Link zur Bestätigung.',
        password: 'Passwort',
        passwordHint: 'Mindestens 8 Zeichen.',
        handle: 'Handle',
        handleHint: '3 bis 30 Buchstaben, Ziffern oder _. So sehen dich andere.',
        submit: 'Registrieren',
    },
};

export default function Register({ open, socialProviders }: Props) {
    const t = useTexts(texts);
    const checks = useFieldChecks();

    if (!open) {
        return (
            <GuestShell title={t.title}>
                <Notice status="warn">{t.closed}</Notice>
                <p className="body ng-muted">
                    {t.have} <TextLink href="/login">{t.signIn}</TextLink>.
                </p>
            </GuestShell>
        );
    }

    return (
        <GuestShell title={t.title} auth>
            <PageHeader title={t.heading} />
            <Card className="app-authform">
                <Form action="/register" method="post" resetOnError={['password']}>
                    {({ errors, processing }) => (
                        <div className="app-stack">
                            <HandleField error={errors.handle} label={t.handle} hint={t.handleHint} />
                            <TextInput
                                label={t.email}
                                name="email"
                                type="email"
                                autoComplete="email"
                                required
                                error={errors.email}
                                check={checks.email}
                                hint={t.emailHint}
                            />
                            <TextInput
                                label={t.password}
                                name="password"
                                type="password"
                                autoComplete="new-password"
                                required
                                error={errors.password}
                                check={checks.password}
                                hint={t.passwordHint}
                            />
                            <TermsConsent error={errors.terms} />
                            <div>
                                <Button type="submit" variant="primary" disabled={processing}>
                                    {t.submit}
                                </Button>
                            </div>
                        </div>
                    )}
                </Form>
            </Card>
            <SocialButtons providers={socialProviders} />
            <p className="body ng-muted">
                {t.have} <TextLink href="/login">{t.signIn}</TextLink>.
            </p>
        </GuestShell>
    );
}
