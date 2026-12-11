import { StatTile } from '@ds';
import { Link } from '@inertiajs/react';
import type { ReactNode } from 'react';

interface Props {
    /** The admin page the tile opens. */
    href: string;
    label: string;
    /** The headline number, formatted. */
    value: ReactNode;
    /** One line under the number: what it counts, or the next number. */
    note?: string;
}

/**
 * A design-system `StatTile` that is also the link to its admin page: the
 * whole tile is the target, its border takes the accent on hover and it
 * shows the focus ring. The link's name is the label, then the number.
 */
export function AdminTile({ href, label, value, note }: Props) {
    return (
        <Link className="app-tile" href={href}>
            <StatTile label={label} value={value} note={note} />
        </Link>
    );
}

/** Tiles (AdminTile or StatTile) in an even grid: as many to a row as fit, fewer on narrow screens. */
export function AdminTiles({ children }: { children?: ReactNode }) {
    return <div className="app-tiles">{children}</div>;
}
