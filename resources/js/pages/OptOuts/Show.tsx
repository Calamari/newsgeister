import { Button, Card, PageHeader } from '@ds';
import { Form } from '@inertiajs/react';

import { GuestShell } from '../../components/GuestShell';

interface Props {
    code: string;
    done: boolean;
}

/** Stopping invite emails to an address. Opening the link changes nothing; the button does. */
export default function Show({ code, done }: Props) {
    return (
        <GuestShell title="No more invites">
            <PageHeader title="No more invites" />
            <Card>
                {done ? (
                    <p className="body">Done. NewsGeister won't send invites to this address again.</p>
                ) : (
                    <Form action={`/opt-out/${code}`} method="post">
                        {({ processing }) => (
                            <div className="app-stack app-stack--tight">
                                <p className="body">
                                    Someone invited you to NewsGeister by email. Stop all invites to this address, from
                                    anyone, for good?
                                </p>
                                <div>
                                    <Button type="submit" variant="primary" disabled={processing}>
                                        Stop invites
                                    </Button>
                                </div>
                            </div>
                        )}
                    </Form>
                )}
            </Card>
        </GuestShell>
    );
}
