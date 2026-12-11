import { Button, Card, PageHeader } from '@ds';
import { useForm } from '@inertiajs/react';
import type { FormEvent } from 'react';

import { UserShell } from '../../components/UserShell';

interface Props {
    /** The signed address the confirmation posts to. */
    action: string;
}

/** The page the emailed link opens for an account without a password: one button deletes it. */
export default function ConfirmDeletion({ action }: Props) {
    const form = useForm({});

    function submit(event: FormEvent) {
        event.preventDefault();
        form.post(action);
    }

    return (
        <UserShell title="Delete your account" area="settings">
            <div className="app-stack">
                <PageHeader title="Delete your account" subtitle="This can't be undone" />
                <Card>
                    <form onSubmit={submit} className="app-stack app-stack--tight">
                        <p className="body ng-soft">
                            Deleting your account removes everything in it at once: sources, rules, votes, saved
                            stories, history, friends, recommendations, comments, invites and agent conversations.
                            Receipts stay for the tax office without your name, and your handle stays blocked for 90
                            days.
                        </p>
                        <div>
                            <Button type="submit" variant="danger" disabled={form.processing}>
                                Delete my account now
                            </Button>
                        </div>
                    </form>
                </Card>
            </div>
        </UserShell>
    );
}
