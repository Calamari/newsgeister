import { Button, Card, PageHeader } from '@ds';
import { useForm } from '@inertiajs/react';
import type { FormEvent } from 'react';

import { GuestShell } from '../../components/GuestShell';
import { TextArea } from '../../components/TextArea';
import { TextInput } from '../../components/TextInput';
import { TextLink } from '../../components/TextLink';
import { useServerMessage, useTexts } from '../../lib/i18n';

interface Props {
    signedIn: boolean;
    /** Whether LEGAL_EMAIL is set; only ever false locally. */
    available: boolean;
}

const texts = {
    en: {
        title: 'Contact',
        subtitle: 'Write to the people who run NewsGeister',
        intro: 'Your message goes to us by email, and we answer by email. You get no copy of it. To report content, use the report form instead.',
        report: 'report form',
        name: 'Your name (optional)',
        email: 'Your email address, for our answer',
        emailSignedIn: 'We answer to your account’s address.',
        message: 'Your message',
        submit: 'Send message',
        unavailable: 'The contact form isn’t set up yet.',
        privacy: 'How we handle your message: ',
        privacyLink: 'privacy policy',
    },
    de: {
        title: 'Kontakt',
        subtitle: 'Schreib den Menschen, die NewsGeister betreiben',
        intro: 'Deine Nachricht erreicht uns per E-Mail, und wir antworten per E-Mail. Du bekommst keine Kopie. Um Inhalte zu melden, nutze bitte das Meldeformular.',
        report: 'Meldeformular',
        name: 'Dein Name (freiwillig)',
        email: 'Deine E-Mail-Adresse, für unsere Antwort',
        emailSignedIn: 'Wir antworten an die Adresse deines Kontos.',
        message: 'Deine Nachricht',
        submit: 'Nachricht senden',
        unavailable: 'Das Kontaktformular ist noch nicht eingerichtet.',
        privacy: 'Wie wir mit deiner Nachricht umgehen: ',
        privacyLink: 'Datenschutzerklärung',
    },
};

/** The contact form, linked from the Impressum: a message to the operator by email (LEGAL_EMAIL). */
export default function Show({ signedIn, available }: Props) {
    const t = useTexts(texts);
    const message = useServerMessage();
    const form = useForm({ name: '', email: '', message: '' });

    function submit(event: FormEvent) {
        event.preventDefault();
        form.post('/contact', {
            preserveScroll: true,
            onSuccess: () => form.reset(),
        });
    }

    return (
        <GuestShell title={t.title}>
            <PageHeader title={t.title} subtitle={t.subtitle} />
            <Card>
                <form onSubmit={submit} className="app-stack">
                    <p className="body ng-soft">
                        {t.intro} <TextLink href="/reports/new">{t.report}</TextLink>
                    </p>
                    {!available && <p className="meta ng-muted">{t.unavailable}</p>}
                    {signedIn ? (
                        <p className="meta ng-muted">{t.emailSignedIn}</p>
                    ) : (
                        <>
                            <TextInput
                                label={t.name}
                                name="name"
                                autoComplete="name"
                                maxLength={200}
                                value={form.data.name}
                                onChange={(event) => form.setData('name', event.target.value)}
                                error={message(form.errors.name)}
                            />
                            <TextInput
                                label={t.email}
                                name="email"
                                type="email"
                                autoComplete="email"
                                required
                                value={form.data.email}
                                onChange={(event) => form.setData('email', event.target.value)}
                                error={message(form.errors.email)}
                            />
                        </>
                    )}
                    <TextArea
                        label={t.message}
                        name="message"
                        required
                        rows={8}
                        maxLength={5000}
                        value={form.data.message}
                        onChange={(event) => form.setData('message', event.target.value)}
                        error={message(form.errors.message)}
                    />
                    <div>
                        <Button type="submit" variant="primary" disabled={form.processing || !available}>
                            {t.submit}
                        </Button>
                    </div>
                    <p className="meta ng-muted">
                        {t.privacy}
                        <TextLink href="/privacy">{t.privacyLink}</TextLink>
                    </p>
                </form>
            </Card>
        </GuestShell>
    );
}
