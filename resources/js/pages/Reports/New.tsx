import { Button, Card, Checkbox, PageHeader, SelectField } from '@ds';
import { useForm } from '@inertiajs/react';
import type { FormEvent } from 'react';

import { GuestShell } from '../../components/GuestShell';
import { TextArea } from '../../components/TextArea';
import { TextLink } from '../../components/TextLink';
import { useServerMessage, useTexts } from '../../lib/i18n';
import { TextInput } from '../../components/TextInput';

interface Props {
    /** The page the form was opened from, if it is one of ours. */
    location: string;
    recommendationId: number;
    commentId: number;
    signedIn: boolean;
}

const texts = {
    en: {
        title: 'Report content',
        subtitle: 'Tell us about illegal content or content that breaks our terms',
        intro: 'We look at every report and tell you our decision if you give an email address. Who reported stays private: the person you report never learns it from us.',
        location: 'Where is it? (the page’s address)',
        locationHint:
            'Filled in with the page you came from. Change it if the content is somewhere else on NewsGeister.',
        reason: 'What is wrong with it?',
        reasons: {
            illegal: 'It is illegal (for example insult, incitement, copyright)',
            harassment: 'Harassment or hate',
            spam: 'Spam or advertising',
            other: 'Something else that breaks the terms',
        },
        explanation: 'Why? Explain what is illegal or breaks the terms',
        explanationHint: 'The more precise, the faster we can decide. Quote the words if you can.',
        name: 'Your name (optional)',
        email: 'Your email address (optional, for our confirmation and decision)',
        emailSignedIn: 'We send the confirmation and our decision to your account’s address.',
        goodFaith: 'I am convinced in good faith that the information in this report is accurate and complete.',
        submit: 'Send report',
        privacy: 'How we handle reports: ',
        privacyLink: 'privacy policy',
    },
    de: {
        title: 'Inhalt melden',
        subtitle: 'Melde rechtswidrige Inhalte oder Verstöße gegen unsere Nutzungsbedingungen',
        intro: 'Wir prüfen jede Meldung und teilen dir unsere Entscheidung mit, wenn du eine E-Mail-Adresse angibst. Wer gemeldet hat, bleibt vertraulich: Die gemeldete Person erfährt es nicht von uns.',
        location: 'Wo ist der Inhalt? (Adresse der Seite)',
        locationHint:
            'Vorausgefüllt mit der Seite, von der du kommst. Ändere sie, wenn der Inhalt woanders auf NewsGeister steht.',
        reason: 'Was ist das Problem?',
        reasons: {
            illegal: 'Er ist rechtswidrig (zum Beispiel Beleidigung, Volksverhetzung, Urheberrecht)',
            harassment: 'Belästigung oder Hass',
            spam: 'Spam oder Werbung',
            other: 'Ein anderer Verstoß gegen die Nutzungsbedingungen',
        },
        explanation: 'Warum? Erkläre, was rechtswidrig ist oder gegen die Bedingungen verstößt',
        explanationHint: 'Je genauer, desto schneller können wir entscheiden. Zitiere die Stelle, wenn du kannst.',
        name: 'Dein Name (freiwillig)',
        email: 'Deine E-Mail-Adresse (freiwillig, für Bestätigung und Entscheidung)',
        emailSignedIn: 'Bestätigung und Entscheidung gehen an die Adresse deines Kontos.',
        goodFaith:
            'Ich bin in gutem Glauben davon überzeugt, dass die Angaben in dieser Meldung richtig und vollständig sind.',
        submit: 'Meldung senden',
        privacy: 'Wie wir mit Meldungen umgehen: ',
        privacyLink: 'Datenschutzerklärung',
    },
};

/** The notice form (Art. 16 DSA), for everyone: location, reason, explanation, optional name and address, good faith. */
export default function New({ location, recommendationId, commentId, signedIn }: Props) {
    const t = useTexts(texts);
    const message = useServerMessage();
    const form = useForm({
        notice: true,
        location,
        recommendationId,
        commentId,
        reason: 'illegal',
        explanation: '',
        name: '',
        email: '',
        goodFaith: false,
    });

    function submit(event: FormEvent) {
        event.preventDefault();
        form.post('/reports', {
            preserveScroll: true,
            onSuccess: () => form.reset('explanation', 'name', 'email', 'goodFaith'),
        });
    }

    return (
        <GuestShell title={t.title} wide>
            <PageHeader title={t.title} subtitle={t.subtitle} />
            <Card>
                <form onSubmit={submit} className="app-stack">
                    <p className="body ng-soft">{t.intro}</p>
                    <TextInput
                        label={t.location}
                        name="location"
                        type="url"
                        value={form.data.location}
                        onChange={(event) => form.setData('location', event.target.value)}
                        error={message(form.errors.location)}
                        hint={t.locationHint}
                    />
                    <SelectField
                        label={t.reason}
                        name="reason"
                        options={(['illegal', 'harassment', 'spam', 'other'] as const).map((value) => ({
                            value,
                            label: t.reasons[value],
                        }))}
                        value={form.data.reason}
                        onChange={(event) => form.setData('reason', event.target.value)}
                    />
                    <TextArea
                        label={t.explanation}
                        name="explanation"
                        value={form.data.explanation}
                        maxLength={2000}
                        rows={6}
                        onChange={(event) => form.setData('explanation', event.target.value)}
                        error={message(form.errors.explanation)}
                        hint={t.explanationHint}
                    />
                    {signedIn ? (
                        <p className="meta ng-muted">{t.emailSignedIn}</p>
                    ) : (
                        <>
                            <TextInput
                                label={t.name}
                                name="name"
                                autoComplete="name"
                                value={form.data.name}
                                onChange={(event) => form.setData('name', event.target.value)}
                                error={message(form.errors.name)}
                            />
                            <TextInput
                                label={t.email}
                                name="email"
                                type="email"
                                autoComplete="email"
                                value={form.data.email}
                                onChange={(event) => form.setData('email', event.target.value)}
                                error={message(form.errors.email)}
                            />
                        </>
                    )}
                    <Checkbox
                        label={t.goodFaith}
                        name="goodFaith"
                        checked={form.data.goodFaith}
                        onChange={(event) => form.setData('goodFaith', event.target.checked)}
                        description={form.errors.goodFaith ? message(form.errors.goodFaith) : undefined}
                    />
                    {form.errors.reason && (
                        <p className="app-error meta" role="alert">
                            {message(form.errors.reason)}
                        </p>
                    )}
                    <div>
                        <Button type="submit" variant="primary" disabled={form.processing}>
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
