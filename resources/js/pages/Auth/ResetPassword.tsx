import { Button, Card, PageHeader, TextField } from '@ds';
import { Form } from '@inertiajs/react';

import { GuestShell } from '../../components/GuestShell';

interface Props {
    token: string;
    email: string;
}

export default function ResetPassword({ token, email }: Props) {
    return (
        <GuestShell title="Choose a new password">
            <PageHeader title="Choose a new password" />
            <Card>
                <Form action="/reset-password" method="post" resetOnError={['password']}>
                    {({ errors, processing }) => (
                        <div className="app-stack">
                            <input type="hidden" name="token" value={token} />
                            <TextField
                                label="Email"
                                name="email"
                                type="email"
                                autoComplete="email"
                                defaultValue={email}
                                required
                                hint={errors.email ?? errors.token}
                            />
                            <TextField
                                label="New password"
                                name="password"
                                type="password"
                                autoComplete="new-password"
                                required
                                hint={errors.password ?? 'At least 8 characters.'}
                            />
                            <div>
                                <Button type="submit" variant="primary" disabled={processing}>
                                    Save the password
                                </Button>
                            </div>
                        </div>
                    )}
                </Form>
            </Card>
        </GuestShell>
    );
}
