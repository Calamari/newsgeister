import { Button, Card, Checkbox, PageHeader, TextField } from '@ds';
import { Form } from '@inertiajs/react';

import { GuestShell } from '../../components/GuestShell';
import { SocialButtons } from '../../components/SocialButtons';
import { TextLink } from '../../components/TextLink';
import type { SocialProvider } from '../../types/app';

interface Props {
    socialProviders: SocialProvider[];
}

export default function Login({ socialProviders }: Props) {
    return (
        <GuestShell title="Sign in">
            <PageHeader title="Sign in" />
            <Card>
                <Form action="/login" method="post" resetOnError={['password']}>
                    {({ errors, processing }) => (
                        <div className="app-stack">
                            <TextField
                                label="Email"
                                name="email"
                                type="email"
                                autoComplete="email"
                                required
                                hint={errors.email}
                            />
                            <TextField
                                label="Password"
                                name="password"
                                type="password"
                                autoComplete="current-password"
                                required
                                hint={errors.password}
                            />
                            <Checkbox label="Keep me signed in" name="remember" value="1" />
                            <div className="app-buttons">
                                <Button type="submit" variant="primary" disabled={processing}>
                                    Sign in
                                </Button>
                                <TextLink href="/forgot-password">Forgot your password?</TextLink>
                            </div>
                        </div>
                    )}
                </Form>
            </Card>
            <SocialButtons providers={socialProviders} />
            <p className="body ng-muted">
                New here? <TextLink href="/register">Create an account</TextLink>.
            </p>
        </GuestShell>
    );
}
