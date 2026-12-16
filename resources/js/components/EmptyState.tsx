import type { ReactNode } from 'react';

/**
 * What a list shows while it has nothing: the ghost of the logo floating in
 * front of an empty news stand, its title, a line of text and, if given, the
 * actions that fill it. It sits on the page ground, without a card.
 *
 * The design system has no illustration for this, so it is drawn here in the
 * logo's colours and strokes. The ghost keeps the logo's shape and eyes but
 * has no newspaper: there is nothing to read yet. It floats and looks around;
 * with reduced motion it stands still. Saved shows an empty bookcase instead
 * of the stand, with one lone bookmark on a shelf.
 */
export function EmptyState({
    title,
    text,
    actions,
    scene = 'stand',
}: {
    title: string;
    text?: ReactNode;
    actions?: ReactNode;
    scene?: 'stand' | 'bookcase';
}) {
    return (
        <section className="app-emptystate">
            {scene === 'bookcase' ? <EmptyBookcase /> : <EmptyStand />}
            <h2 className="title-section app-emptystate__title">{title}</h2>
            {text && <p className="body ng-soft app-emptystate__text">{text}</p>}
            {actions && <div className="app-buttons app-emptystate__actions">{actions}</div>}
        </section>
    );
}

export function EmptyStand() {
    return (
        <svg className="app-emptystand" aria-hidden="true" width={300} height={208} viewBox="0 0 260 180">
            <path className="app-emptystand__floor" d="M16 168h228" strokeWidth="3" strokeLinecap="round" />

            <path className="app-emptystand__wall" d="M80 46h140v116H80z" strokeWidth="3" strokeLinejoin="round" />
            <path
                className="app-emptystand__web"
                d="M220 76a22 22 0 0 1-22-22M220 68a14 14 0 0 1-14-14M220 54l-18 18"
                strokeWidth="1.5"
            />
            <path
                className="app-emptystand__shelf"
                d="M92 82h116M92 110h116M94 82l-6-10M206 82l6-10M94 110l-6-10M206 110l6-10"
                strokeWidth="3"
                strokeLinecap="round"
            />
            <path
                className="app-emptystand__awning"
                d="M62 26h176v18a11 11 0 0 1-22 0a11 11 0 0 1-22 0a11 11 0 0 1-22 0a11 11 0 0 1-22 0a11 11 0 0 1-22 0a11 11 0 0 1-22 0a11 11 0 0 1-22 0a11 11 0 0 1-22 0z"
                strokeWidth="3"
                strokeLinejoin="round"
            />
            <path className="app-emptystand__counter" d="M66 136h168v26H66z" strokeWidth="3" strokeLinejoin="round" />

            <Ghost />
        </svg>
    );
}

function EmptyBookcase() {
    return (
        <svg className="app-emptystand" aria-hidden="true" width={300} height={208} viewBox="0 0 260 180">
            <path className="app-emptystand__floor" d="M16 168h228" strokeWidth="3" strokeLinecap="round" />

            <path className="app-emptystand__wall" d="M84 24h136v138H84z" strokeWidth="3" strokeLinejoin="round" />
            <path className="app-emptystand__back" d="M96 34h112v112H96z" />
            <path
                className="app-emptystand__web"
                d="M208 56a22 22 0 0 1-22-22M208 48a14 14 0 0 1-14-14M208 34l-16 16"
                strokeWidth="1.5"
            />
            <path
                className="app-emptystand__board"
                d="M96 34h112v112H96zM96 62h112M96 90h112M96 118h112"
                strokeWidth="3"
                strokeLinejoin="round"
            />
            <path className="app-emptystand__awning" d="M76 14h152v10H76z" strokeWidth="3" strokeLinejoin="round" />
            <path className="app-emptystand__bookmark" d="M170 91h12v17l-6-5-6 5z" />

            <Ghost />
        </svg>
    );
}

function Ghost() {
    return (
        <>
            <ellipse className="app-emptystand__shade" cx="78" cy="168" rx="34" ry="5" />
            <g className="app-emptystand__ghost">
                <g transform="translate(18 34)">
                    <path
                        className="ng-logo__body"
                        d="M20 60a40 40 0 0 1 80 0v55l-13-10-13 10-14-10-14 10-13-10-13 10z"
                    />
                    <g className="app-emptystand__eyes">
                        <circle className="ng-logo__eye" cx="48" cy="52" r="7" />
                        <circle className="ng-logo__eye" cx="72" cy="52" r="7" />
                    </g>
                    <circle className="ng-logo__hand" cx="20" cy="88" r="6" strokeWidth="2" />
                    <circle className="ng-logo__hand" cx="100" cy="88" r="6" strokeWidth="2" />
                </g>
            </g>
        </>
    );
}
