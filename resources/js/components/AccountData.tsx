import { Button, Card } from '@ds';
import { useForm } from '@inertiajs/react';
import type { FormEvent } from 'react';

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

function formatTime(iso: string | null): string {
    return iso ? new Date(iso).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' }) : '';
}

/** "Download my data": a ZIP of JSON files, built in the background, linked by email for 7 days. */
export function DataExport({ view }: { view: ExportView }) {
    const request = useForm({});
    const errors = request.errors as Record<string, string | undefined>;

    function submit(event: FormEvent) {
        event.preventDefault();
        request.post('/settings/exports', { preserveScroll: true });
    }

    return (
        <Card id="data">
            <form onSubmit={submit} className="app-stack app-stack--tight">
                <CardHeading>Your data</CardHeading>
                <p className="body ng-soft">
                    Download everything NewsGeister keeps about you: a ZIP of JSON files with a README. We email you a
                    link when it&apos;s ready; it works for 7 days, signed in. Other people appear by handle only.
                </p>
                {view.status === 'pending' && (
                    <p className="meta ng-muted">
                        Your export is being put together. The email follows in a few minutes.
                    </p>
                )}
                {view.status === 'ready' && (
                    <p className="meta ng-muted">
                        Your export from {formatTime(view.createdAt)} is ready until {formatTime(view.expiresAt)}.{' '}
                        <a className="app-link app-underline" href={view.url}>
                            Download it
                        </a>
                    </p>
                )}
                {view.status === 'expired' && (
                    <p className="meta ng-muted">Your last export expired and was deleted.</p>
                )}
                {view.nextAt && (
                    <p className="meta ng-muted">You can ask for a new one after {formatTime(view.nextAt)}.</p>
                )}
                {errors.export && (
                    <p className="app-error meta" role="alert">
                        {errors.export}
                    </p>
                )}
                <div>
                    <Button type="submit" disabled={request.processing || view.nextAt !== null}>
                        Download my data
                    </Button>
                </div>
            </form>
        </Card>
    );
}

/** "Delete my account": type the handle and the password, or confirm by email without a password. */
export function AccountDeletion({ handle, hasPassword }: { handle: string; hasPassword: boolean }) {
    const form = useForm({ handle: '', password: '' });
    const ready = form.data.handle.replace(/^@/, '').toLowerCase() === handle.toLowerCase();

    function submit(event: FormEvent) {
        event.preventDefault();
        form.post('/settings/deletion', { preserveScroll: true, onSuccess: () => form.reset() });
    }

    return (
        <Card id="delete">
            <form onSubmit={submit} className="app-stack app-stack--tight">
                <CardHeading>Delete my account</CardHeading>
                <p className="body ng-soft">
                    This deletes your account and everything in it at once: sources, rules, votes, saved stories,
                    history, friends, recommendations, comments, invites and agent conversations. It can&apos;t be
                    undone. Receipts stay for the tax office without your name, and your handle stays blocked for 90
                    days. Download your data first if you want a copy.
                </p>
                <TextInput
                    label={`Type your handle, ${handle}, to confirm`}
                    name="handle"
                    autoComplete="off"
                    value={form.data.handle}
                    onChange={(event) => form.setData('handle', event.target.value)}
                    error={form.errors.handle}
                />
                {hasPassword ? (
                    <TextInput
                        label="Password"
                        name="password"
                        type="password"
                        autoComplete="current-password"
                        value={form.data.password}
                        onChange={(event) => form.setData('password', event.target.value)}
                        error={form.errors.password}
                    />
                ) : (
                    <p className="meta ng-muted">
                        Your account has no password: we email you a link to confirm, valid for an hour.
                    </p>
                )}
                <div>
                    <Button type="submit" variant="danger" disabled={form.processing || !ready}>
                        {hasPassword ? 'Delete my account' : 'Email me the link'}
                    </Button>
                </div>
            </form>
        </Card>
    );
}
