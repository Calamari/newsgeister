import { Link } from '@inertiajs/react';
import type { ReactNode } from 'react';

interface Props {
    href: string;
    /** Leaves the app: a plain link that opens in a new tab. */
    external?: boolean;
    children?: ReactNode;
}

/** A link in running content or a table cell: `ink`, turning `accent` on hover. */
export function TextLink({ href, external, children }: Props) {
    if (external) {
        return (
            <a className="app-link" href={href} target="_blank" rel="noreferrer">
                {children}
            </a>
        );
    }

    return (
        <Link className="app-link" href={href}>
            {children}
        </Link>
    );
}
