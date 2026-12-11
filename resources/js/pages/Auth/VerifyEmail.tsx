import { Button, Card, PageHeader } from '@ds';
import { Form, Link, usePage } from '@inertiajs/react';

import { GuestShell } from '../../components/GuestShell';
import { useTexts } from '../../lib/i18n';

interface Props {
    email: string;
}

const texts = {
    en: {
        title: 'Confirm your email',
        sent: 'We’ve sent a link to',
        open: (signedIn: boolean) =>
            `Open it to start your stream${signedIn ? '' : ', then sign in'}. The link works for an hour.`,
        wrong: 'Wrong address?',
        change: 'Change it in Settings',
        again: 'Send the link again',
        signOut: 'Sign out',
        signIn: 'Sign in',
    },
    de: {
        title: 'E-Mail-Adresse bestätigen',
        sent: 'Wir haben einen Link geschickt an',
        open: (signedIn: boolean) =>
            `Öffne ihn, um deinen Stream zu starten${signedIn ? '' : ', und melde dich dann an'}. Der Link gilt eine Stunde.`,
        wrong: 'Falsche Adresse?',
        change: 'In den Einstellungen ändern',
        again: 'Link noch einmal senden',
        signOut: 'Abmelden',
        signIn: 'Anmelden',
    },
};

export default function VerifyEmail({ email }: Props) {
    const signedIn = usePage().props.auth.user !== null;
    const t = useTexts(texts);

    return (
        <GuestShell title={t.title}>
            <PageHeader title={t.title} />
            <Card>
                <div className="app-stack">
                    <p className="body ng-soft">
                        {t.sent} <span className="body-strong">{email}</span>. {t.open(signedIn)}
                    </p>
                    {signedIn && (
                        <p className="meta ng-muted">
                            {t.wrong}{' '}
                            <Link className="app-link" href="/settings">
                                {t.change}
                            </Link>
                            .
                        </p>
                    )}
                    <Form action="/email/verification-notification" method="post">
                        {({ processing }) => (
                            <div className="app-buttons">
                                <Button type="submit" variant="primary" disabled={processing}>
                                    {t.again}
                                </Button>
                                {signedIn ? (
                                    <Link className="app-link" href="/logout" method="post" as="button">
                                        {t.signOut}
                                    </Link>
                                ) : (
                                    <Link className="app-link" href="/login">
                                        {t.signIn}
                                    </Link>
                                )}
                            </div>
                        )}
                    </Form>
                </div>
            </Card>
        </GuestShell>
    );
}
