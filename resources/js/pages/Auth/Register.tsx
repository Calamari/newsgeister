import { Button, Card, PageHeader, TextField } from '@ds';
import { Form } from '@inertiajs/react';

import { GuestShell } from '../../components/GuestShell';
import { HandleField } from '../../components/HandleField';
import { Notice } from '../../components/Notice';
import { SocialButtons } from '../../components/SocialButtons';
import { TextLink } from '../../components/TextLink';
import type { SocialProvider } from '../../types/app';

interface Props {
    open: boolean;
    socialProviders: SocialProvider[];
}

export default function Register({ open, socialProviders }: Props) {
    if (!open) {
        return (
            <GuestShell title="Sign up">
                <Notice status="warn">Sign-ups are closed right now. Please come back later.</Notice>
                <p className="body ng-muted">
                    Already have an account? <TextLink href="/login">Sign in</TextLink>.
                </p>
            </GuestShell>
        );
    }

    return (
        <GuestShell title="Sign up">
            <PageHeader title="Create your account" />
            <Card>
                <Form action="/register" method="post" resetOnError={['password']}>
                    {({ errors, processing }) => (
                        <div className="app-stack">
                            <HandleField error={errors.handle} />
                            <TextField
                                label="Email"
                                name="email"
                                type="email"
                                autoComplete="email"
                                required
                                hint={errors.email ?? 'Never shown to other people. We send a link to confirm it.'}
                            />
                            <TextField
                                label="Password"
                                name="password"
                                type="password"
                                autoComplete="new-password"
                                required
                                hint={errors.password ?? 'At least 8 characters.'}
                            />
                            <div>
                                <Button type="submit" variant="primary" disabled={processing}>
                                    Sign up
                                </Button>
                            </div>
                        </div>
                    )}
                </Form>
            </Card>
            <SocialButtons providers={socialProviders} />
            <p className="body ng-muted">
                Already have an account? <TextLink href="/login">Sign in</TextLink>.
            </p>
        </GuestShell>
    );
}
