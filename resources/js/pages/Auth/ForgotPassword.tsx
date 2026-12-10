import { Button, Card, PageHeader, TextField } from '@ds';
import { Form } from '@inertiajs/react';

import { GuestShell } from '../../components/GuestShell';
import { TextLink } from '../../components/TextLink';

export default function ForgotPassword() {
    return (
        <GuestShell title="Reset your password">
            <PageHeader title="Reset your password" />
            <Card>
                <Form action="/forgot-password" method="post">
                    {({ errors, processing }) => (
                        <div className="app-stack">
                            <p className="body ng-soft">
                                Enter the email of your account and we&apos;ll send you a link to choose a new password.
                            </p>
                            <TextField
                                label="Email"
                                name="email"
                                type="email"
                                autoComplete="email"
                                required
                                hint={errors.email}
                            />
                            <div>
                                <Button type="submit" variant="primary" disabled={processing}>
                                    Send the link
                                </Button>
                            </div>
                        </div>
                    )}
                </Form>
            </Card>
            <p className="body ng-muted">
                Remembered it? <TextLink href="/login">Sign in</TextLink>.
            </p>
        </GuestShell>
    );
}
