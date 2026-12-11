import { Button, Card, PageHeader } from '@ds';
import { Form } from '@inertiajs/react';

import { GuestShell } from '../../components/GuestShell';
import { useTexts } from '../../lib/i18n';

interface Props {
    code: string;
    done: boolean;
}

const texts = {
    en: {
        title: 'No more invites',
        done: 'Done. NewsGeister won’t send invites to this address again.',
        ask: 'Someone invited you to NewsGeister by email. Stop all invites to this address, from anyone, for good?',
        button: 'Stop invites',
    },
    de: {
        title: 'Keine Einladungen mehr',
        done: 'Erledigt. NewsGeister schickt an diese Adresse keine Einladungen mehr.',
        ask: 'Jemand hat dich per E-Mail zu NewsGeister eingeladen. Alle Einladungen an diese Adresse, von allen, dauerhaft stoppen?',
        button: 'Einladungen stoppen',
    },
};

/** Stopping invite emails to an address. Opening the link changes nothing; the button does. */
export default function Show({ code, done }: Props) {
    const t = useTexts(texts);

    return (
        <GuestShell title={t.title}>
            <PageHeader title={t.title} />
            <Card>
                {done ? (
                    <p className="body">{t.done}</p>
                ) : (
                    <Form action={`/opt-out/${code}`} method="post">
                        {({ processing }) => (
                            <div className="app-stack app-stack--tight">
                                <p className="body">{t.ask}</p>
                                <div>
                                    <Button type="submit" variant="primary" disabled={processing}>
                                        {t.button}
                                    </Button>
                                </div>
                            </div>
                        )}
                    </Form>
                )}
            </Card>
        </GuestShell>
    );
}
