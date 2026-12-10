import { Button, Card, PageHeader } from '@ds';
import { Form, Link, usePage } from '@inertiajs/react';

import { GuestShell } from '../../components/GuestShell';

interface Props {
    email: string;
}

export default function VerifyEmail({ email }: Props) {
    const signedIn = usePage().props.auth.user !== null;

    return (
        <GuestShell title="Confirm your email">
            <PageHeader title="Confirm your email" />
            <Card>
                <div className="app-stack">
                    <p className="body ng-soft">
                        We&apos;ve sent a link to <span className="body-strong">{email}</span>. Open it to start your
                        stream{signedIn ? '' : ', then sign in'}. The link works for an hour.
                    </p>
                    {signedIn && (
                        <p className="meta ng-muted">
                            Wrong address?{' '}
                            <Link className="app-link" href="/settings">
                                Change it in Settings
                            </Link>
                            .
                        </p>
                    )}
                    <Form action="/email/verification-notification" method="post">
                        {({ processing }) => (
                            <div className="app-buttons">
                                <Button type="submit" variant="primary" disabled={processing}>
                                    Send the link again
                                </Button>
                                {signedIn ? (
                                    <Link className="app-link" href="/logout" method="post" as="button">
                                        Sign out
                                    </Link>
                                ) : (
                                    <Link className="app-link" href="/login">
                                        Sign in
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
