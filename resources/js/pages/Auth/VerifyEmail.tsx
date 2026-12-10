import { Button, Card, PageHeader } from '@ds';
import { Form, Link } from '@inertiajs/react';

import { GuestShell } from '../../components/GuestShell';

interface Props {
    email: string;
}

export default function VerifyEmail({ email }: Props) {
    return (
        <GuestShell title="Confirm your email">
            <PageHeader title="Confirm your email" />
            <Card>
                <div className="app-stack">
                    <p className="body ng-soft">
                        We&apos;ve sent a link to <span className="body-strong">{email}</span>. Open it to start your
                        stream. The link works for an hour.
                    </p>
                    <Form action="/email/verification-notification" method="post">
                        {({ processing }) => (
                            <div className="app-buttons">
                                <Button type="submit" variant="primary" disabled={processing}>
                                    Send the link again
                                </Button>
                                <Link className="app-link" href="/logout" method="post" as="button">
                                    Sign out
                                </Link>
                            </div>
                        )}
                    </Form>
                </div>
            </Card>
        </GuestShell>
    );
}
