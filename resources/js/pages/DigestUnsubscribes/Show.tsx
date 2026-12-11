import { Button, Card, PageHeader } from '@ds';
import { Form } from '@inertiajs/react';

import { GuestShell } from '../../components/GuestShell';

interface Props {
    code: string;
    done: boolean;
}

/** Turning the morning digest off from its email. Opening the link changes nothing; the button does. */
export default function Show({ code, done }: Props) {
    return (
        <GuestShell title="Morning digest">
            <PageHeader title="Morning digest" />
            <Card>
                {done ? (
                    <p className="body">
                        Done. The morning digest is off. You can turn it on again in Settings whenever you like.
                    </p>
                ) : (
                    <Form action={`/digest/unsubscribe/${code}`} method="post">
                        {({ processing }) => (
                            <div className="app-stack app-stack--tight">
                                <p className="body">Stop the morning digest email? Nothing else changes.</p>
                                <div>
                                    <Button type="submit" variant="primary" disabled={processing}>
                                        Unsubscribe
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
