import type { ReactNode } from 'react';

/** Blocks of a screen, one under the other, `space-20` apart. */
export function Stack({ children }: { children?: ReactNode }) {
    return <div className="app-stack">{children}</div>;
}

/** A wrapping row of cards or stat tiles, `space-20` apart. Cards share the row and wrap below 320px. */
export function Row({ children }: { children?: ReactNode }) {
    return <div className="app-row">{children}</div>;
}

/** The `title-section` heading a card starts with. `as` sets its level; h2 by default. */
export function CardHeading({ as: Tag = 'h2', children }: { as?: 'h2' | 'h3'; children?: ReactNode }) {
    return <Tag className="title-section app-cardhead">{children}</Tag>;
}

/** Lines stacked in one table cell or list entry: a title, then `meta` lines below it. */
export function Lines({ children }: { children?: ReactNode }) {
    return <div className="app-lines">{children}</div>;
}
