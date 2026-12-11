import { Button, Card, PageHeader } from '@ds';
import { Form } from '@inertiajs/react';

import { GuestShell } from '../../components/GuestShell';

interface Props {
    code: string;
    done: boolean;
    /** The person's summary language, the digest's: en or de. */
    language: string;
}

const texts = {
    en: {
        title: 'Morning digest',
        ask: 'Stop the morning digest email? Nothing else changes.',
        button: 'Unsubscribe',
        done: 'Done. The morning digest is off. You can turn it on again in Settings whenever you like.',
    },
    de: {
        title: 'Morgen-Digest',
        ask: 'Den Morgen-Digest per E-Mail abbestellen? Sonst ändert sich nichts.',
        button: 'Abbestellen',
        done: 'Erledigt. Der Morgen-Digest ist aus. Du kannst ihn in den Einstellungen jederzeit wieder einschalten.',
    },
};

/** Turning the morning digest off from its email, in the digest's language. Opening the link changes nothing; the button does. */
export default function Show({ code, done, language }: Props) {
    const t = language === 'de' ? texts.de : texts.en;

    return (
        <GuestShell title={t.title}>
            <div lang={language === 'de' ? 'de' : 'en'}>
                <PageHeader title={t.title} />
                <Card>
                    {done ? (
                        <p className="body">{t.done}</p>
                    ) : (
                        <Form action={`/digest/unsubscribe/${code}`} method="post">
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
            </div>
        </GuestShell>
    );
}
