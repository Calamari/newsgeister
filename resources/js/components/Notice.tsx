import { Card, StatusBadge } from '@ds';
import { Link } from '@inertiajs/react';
import type { ReactNode } from 'react';

export interface NoticeLink {
    href: string;
    label: string;
}

interface Props {
    status?: 'ok' | 'warn';
    children?: ReactNode;
    /** Where to change what just happened ("Change it in Settings"). */
    link?: NoticeLink;
}

/** A one-line message about what just happened or what is wrong, in a small `Card` with a `StatusBadge`. */
export function Notice({ status = 'ok', children, link }: Props) {
    return (
        <Card padding="sm" role={status === 'warn' ? 'alert' : 'status'}>
            {link ? (
                <div className="app-buttons">
                    <StatusBadge status={status}>{children}</StatusBadge>
                    <Link className="app-link app-underline meta" href={link.href}>
                        {link.label}
                    </Link>
                </div>
            ) : (
                <StatusBadge status={status}>{children}</StatusBadge>
            )}
        </Card>
    );
}

/** The flash's toastLink, when the server sent one. */
export function toastLink(value: unknown): NoticeLink | undefined {
    if (typeof value !== 'object' || value === null) {
        return undefined;
    }
    const { href, label } = value as Record<string, unknown>;

    return typeof href === 'string' && typeof label === 'string' ? { href, label } : undefined;
}

interface NoticeBoxProps {
    status?: 'ok' | 'warn' | 'agent';
    /** A few words in the badge: "Payment failed", "Finishing your upgrade…". */
    title: string;
    /** The explanation, as body copy. */
    children?: ReactNode;
    /** Buttons that fix it. */
    actions?: ReactNode;
}

/**
 * A notice with more to say than a badge holds: the badge names it, the
 * paragraph below explains it and the buttons under that fix it. The same
 * small `Card` as `Notice`; warnings are announced at once, the rest
 * politely.
 */
export function NoticeBox({ status = 'ok', title, children, actions }: NoticeBoxProps) {
    return (
        <Card padding="sm" role={status === 'warn' ? 'alert' : 'status'}>
            <div className="app-stack app-stack--tight">
                <StatusBadge status={status}>{title}</StatusBadge>
                {children && <p className="body ng-soft">{children}</p>}
                {actions && <div className="app-buttons">{actions}</div>}
            </div>
        </Card>
    );
}
