import { Button, Card, PageHeader } from '@ds';
import { Form } from '@inertiajs/react';

import { GuestShell } from '../../components/GuestShell';
import { HandleField } from '../../components/HandleField';

interface Props {
    provider: string;
    suggestion: string;
}

export default function ChooseHandle({ provider, suggestion }: Props) {
    return (
        <GuestShell title="Choose a handle">
            <PageHeader title="Choose a handle" />
            <Card>
                <Form action="/signup/handle" method="post">
                    {({ errors, processing }) => (
                        <div className="app-stack">
                            <p className="body ng-soft">
                                {provider} confirmed your email. One more step: the handle is how other people will see
                                you. Your email is never shown.
                            </p>
                            <HandleField initial={suggestion} error={errors.handle} />
                            <div>
                                <Button type="submit" variant="primary" disabled={processing}>
                                    Create my account
                                </Button>
                            </div>
                        </div>
                    )}
                </Form>
            </Card>
        </GuestShell>
    );
}
