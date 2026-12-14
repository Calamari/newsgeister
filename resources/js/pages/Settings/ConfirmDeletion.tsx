import { Button, Card, PageHeader } from '@ds';
import { useForm } from '@inertiajs/react';
import type { FormEvent } from 'react';

import { UserShell } from '../../components/UserShell';
import { useTexts } from '../../lib/i18n';

const texts = {
    en: {
        title: 'Delete your account',
        subtitle: "This can't be undone",
        text: 'Deleting your account removes everything in it at once: sources, rules, votes, saved stories, history, friends, recommendations, comments, invites and agent conversations. Receipts stay for the tax office without your name, and your handle stays blocked for 90 days.',
        now: 'Delete my account now',
    },
    de: {
        title: 'Dein Konto löschen',
        subtitle: 'Das lässt sich nicht rückgängig machen',
        text: 'Wenn du dein Konto löschst, wird alles darin sofort entfernt: Quellen, Regeln, Bewertungen, gemerkte Artikel, Verlauf, Freunde, Empfehlungen, Kommentare, Einladungen und Gespräche mit dem Agenten. Quittungen bleiben ohne deinen Namen für das Finanzamt erhalten, und dein Handle bleibt 90 Tage gesperrt.',
        now: 'Mein Konto jetzt löschen',
    },
};

interface Props {
    /** The signed address the confirmation posts to. */
    action: string;
}

/** The page the emailed link opens for an account without a password: one button deletes it. */
export default function ConfirmDeletion({ action }: Props) {
    const t = useTexts(texts);
    const form = useForm({});

    function submit(event: FormEvent) {
        event.preventDefault();
        form.post(action);
    }

    return (
        <UserShell title={t.title} area="settings">
            <div className="app-stack">
                <PageHeader title={t.title} subtitle={t.subtitle} />
                <Card>
                    <form onSubmit={submit} className="app-stack app-stack--tight">
                        <p className="body ng-soft">{t.text}</p>
                        <div>
                            <Button type="submit" variant="danger" disabled={form.processing}>
                                {t.now}
                            </Button>
                        </div>
                    </form>
                </Card>
            </div>
        </UserShell>
    );
}
