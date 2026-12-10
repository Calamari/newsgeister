import { Card, StatusBadge } from '@ds';
import type { ReactNode } from 'react';

interface Props {
    status?: 'ok' | 'warn';
    children?: ReactNode;
}

/** A one-line message about what just happened or what is wrong, in a small `Card` with a `StatusBadge`. */
export function Notice({ status = 'ok', children }: Props) {
    return (
        <Card padding="sm" role={status === 'warn' ? 'alert' : 'status'}>
            <StatusBadge status={status}>{children}</StatusBadge>
        </Card>
    );
}
