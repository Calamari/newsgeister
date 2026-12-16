import { Button, Card, PageHeader } from '@ds';
import { Form } from '@inertiajs/react';

import { GuestShell } from '../../components/GuestShell';
import { useFieldChecks } from '../../lib/fieldChecks';
import { useTexts } from '../../lib/i18n';
import { TextInput } from '../../components/TextInput';

interface Props {
    token: string;
    email: string;
}

const texts = {
    en: {
        title: 'Choose a new password',
        email: 'Email',
        password: 'New password',
        hint: 'At least 8 characters.',
        submit: 'Save the password',
    },
    de: {
        title: 'Neues Passwort wählen',
        email: 'E-Mail',
        password: 'Neues Passwort',
        hint: 'Mindestens 8 Zeichen.',
        submit: 'Passwort speichern',
    },
};

export default function ResetPassword({ token, email }: Props) {
    const t = useTexts(texts);
    const checks = useFieldChecks();

    return (
        <GuestShell title={t.title} auth>
            <PageHeader title={t.title} />
            <Card className="app-authform">
                <Form action="/reset-password" method="post" resetOnError={['password']}>
                    {({ errors, processing }) => (
                        <div className="app-stack">
                            <input type="hidden" name="token" value={token} />
                            <TextInput
                                label={t.email}
                                name="email"
                                type="email"
                                autoComplete="email"
                                defaultValue={email}
                                required
                                error={errors.email ?? errors.token}
                            />
                            <TextInput
                                label={t.password}
                                name="password"
                                type="password"
                                autoComplete="new-password"
                                required
                                error={errors.password}
                                check={checks.password}
                                hint={t.hint}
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
        </GuestShell>
    );
}
