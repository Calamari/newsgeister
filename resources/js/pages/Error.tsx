import { Card, Logo } from '@ds';
import { Head } from '@inertiajs/react';

interface Props {
    error: {
        status: number;
        message: string;
    };
}

export default function Error({ error }: Props) {
    return (
        <div className="ng-shell">
            <Head title={`${error.status}`} />
            <div className="ng-shell__inner app-stack">
                <header className="ng-shell__header">
                    <Logo />
                </header>
                <Card>
                    <h1 className="title-page app-cardhead">{error.status}</h1>
                    <p className="body ng-muted">{error.message}</p>
                </Card>
            </div>
        </div>
    );
}
