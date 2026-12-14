import { Button, Card } from '@ds';
import { useForm } from '@inertiajs/react';
import type { FormEvent } from 'react';

import { useFormat } from '../lib/format';
import { useTexts } from '../lib/i18n';
import { CardHeading } from './Layout';
import { TextInput } from './TextInput';

/** The person's latest data export, as the settings page shows it. */
export interface ExportView {
    /** Empty when there is none; "expired" once its file is gone. */
    status: '' | 'pending' | 'ready' | 'failed' | 'expired';
    createdAt: string | null;
    expiresAt: string | null;
    url: string;
    nextAt: string | null;
}

const texts = {
    en: {
        yourData: 'Your data',
        exportText:
            'Download everything NewsGeister keeps about you: a ZIP of JSON files with a README. We email you a link when it’s ready; it works for 7 days, signed in. Other people appear by handle only.',
        pending: 'Your export is being put together. The email follows in a few minutes.',
        ready: (from: string, until: string) => `Your export from ${from} is ready until ${until}.`,
        download: 'Download it',
        expired: 'Your last export expired and was deleted.',
        next: (at: string) => `You can ask for a new one after ${at}.`,
        downloadMine: 'Download my data',
        deleteMine: 'Delete my account',
        deleteText:
            'This deletes your account and everything in it at once: sources, rules, votes, saved stories, history, friends, recommendations, comments, invites and agent conversations. It can’t be undone. Receipts stay for the tax office without your name, and your handle stays blocked for 90 days. Download your data first if you want a copy.',
        typeHandle: (handle: string) => `Type your handle, ${handle}, to confirm`,
        password: 'Password',
        noPassword: 'Your account has no password: we email you a link to confirm, valid for an hour.',
        emailLink: 'Email me the link',
    },
    de: {
        yourData: 'Deine Daten',
        exportText:
            'Lade alles herunter, was NewsGeister über dich speichert: ein ZIP mit JSON-Dateien und einer README. Wir schicken dir einen Link per E-Mail, sobald es fertig ist; er funktioniert 7 Tage lang, wenn du angemeldet bist. Andere Menschen erscheinen nur mit ihrem Handle.',
        pending: 'Dein Export wird zusammengestellt. Die E-Mail kommt in ein paar Minuten.',
        ready: (from: string, until: string) => `Dein Export vom ${from} liegt bis ${until} bereit.`,
        download: 'Herunterladen',
        expired: 'Dein letzter Export ist abgelaufen und wurde gelöscht.',
        next: (at: string) => `Einen neuen kannst du ab ${at} anfordern.`,
        downloadMine: 'Meine Daten herunterladen',
        deleteMine: 'Mein Konto löschen',
        deleteText:
            'Damit löschst du dein Konto und alles darin sofort: Quellen, Regeln, Bewertungen, gemerkte Artikel, Verlauf, Freunde, Empfehlungen, Kommentare, Einladungen und Gespräche mit dem Agenten. Das lässt sich nicht rückgängig machen. Quittungen bleiben ohne deinen Namen für das Finanzamt erhalten, und dein Handle bleibt 90 Tage gesperrt. Lade vorher deine Daten herunter, wenn du eine Kopie möchtest.',
        typeHandle: (handle: string) => `Gib zur Bestätigung deinen Handle ein: ${handle}`,
        password: 'Passwort',
        noPassword:
            'Dein Konto hat kein Passwort: Wir schicken dir einen Bestätigungslink per E-Mail, der eine Stunde gilt.',
        emailLink: 'Link per E-Mail schicken',
    },
};

/** "Download my data": a ZIP of JSON files, built in the background, linked by email for 7 days. */
export function DataExport({ view }: { view: ExportView }) {
    const t = useTexts(texts);
    const format = useFormat();
    const formatTime = (iso: string | null) =>
        iso ? format.dateTime(iso, { dateStyle: 'medium', timeStyle: 'short' }) : '';
    const request = useForm({});
    const errors = request.errors as Record<string, string | undefined>;

    function submit(event: FormEvent) {
        event.preventDefault();
        request.post('/settings/exports', { preserveScroll: true });
    }

    return (
        <Card id="data">
            <form onSubmit={submit} className="app-stack app-stack--tight">
                <CardHeading>{t.yourData}</CardHeading>
                <p className="body ng-soft">{t.exportText}</p>
                {view.status === 'pending' && <p className="meta ng-muted">{t.pending}</p>}
                {view.status === 'ready' && (
                    <p className="meta ng-muted">
                        {t.ready(formatTime(view.createdAt), formatTime(view.expiresAt))}{' '}
                        <a className="app-link app-underline" href={view.url}>
                            {t.download}
                        </a>
                    </p>
                )}
                {view.status === 'expired' && <p className="meta ng-muted">{t.expired}</p>}
                {view.nextAt && <p className="meta ng-muted">{t.next(formatTime(view.nextAt))}</p>}
                {errors.export && (
                    <p className="app-error meta" role="alert">
                        {errors.export}
                    </p>
                )}
                <div>
                    <Button type="submit" disabled={request.processing || view.nextAt !== null}>
                        {t.downloadMine}
                    </Button>
                </div>
            </form>
        </Card>
    );
}

/** "Delete my account": type the handle and the password, or confirm by email without a password. */
export function AccountDeletion({ handle, hasPassword }: { handle: string; hasPassword: boolean }) {
    const t = useTexts(texts);
    const form = useForm({ handle: '', password: '' });
    const ready = form.data.handle.replace(/^@/, '').toLowerCase() === handle.toLowerCase();

    function submit(event: FormEvent) {
        event.preventDefault();
        form.post('/settings/deletion', { preserveScroll: true, onSuccess: () => form.reset() });
    }

    return (
        <Card id="delete">
            <form onSubmit={submit} className="app-stack app-stack--tight">
                <CardHeading>{t.deleteMine}</CardHeading>
                <p className="body ng-soft">{t.deleteText}</p>
                <TextInput
                    label={t.typeHandle(handle)}
                    name="handle"
                    autoComplete="off"
                    value={form.data.handle}
                    onChange={(event) => form.setData('handle', event.target.value)}
                    error={form.errors.handle}
                />
                {hasPassword ? (
                    <TextInput
                        label={t.password}
                        name="password"
                        type="password"
                        autoComplete="current-password"
                        value={form.data.password}
                        onChange={(event) => form.setData('password', event.target.value)}
                        error={form.errors.password}
                    />
                ) : (
                    <p className="meta ng-muted">{t.noPassword}</p>
                )}
                <div>
                    <Button type="submit" variant="danger" disabled={form.processing || !ready}>
                        {hasPassword ? t.deleteMine : t.emailLink}
                    </Button>
                </div>
            </form>
        </Card>
    );
}
