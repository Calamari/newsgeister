import { Button } from '@ds';
import { useId, type ReactNode } from 'react';

import { useTexts } from '../lib/i18n';

interface ErrorText {
    title: string;
    text: string;
}

const texts: Record<'en' | 'de', { home: string; back: string; errors: Record<number, ErrorText>; other: ErrorText }> =
    {
        en: {
            home: 'Go to the start page',
            back: 'Go back',
            errors: {
                403: { title: 'Not allowed', text: 'You can’t open this page.' },
                404: { title: 'Page not found', text: 'This page doesn’t exist, or it was removed.' },
                419: {
                    title: 'Page expired',
                    text: 'The page was open too long. Reload it and try again; nothing was sent.',
                },
                429: { title: 'Too many requests', text: 'You did that a lot just now. Wait a minute and try again.' },
                500: {
                    title: 'Something went wrong',
                    text: 'This is our fault, and we’ve been told. Try again in a moment.',
                },
                503: {
                    title: 'Down for maintenance',
                    text: 'NewsGeister is being updated. Try again in a few minutes.',
                },
            },
            other: { title: 'Something went wrong', text: 'Try again in a moment.' },
        },
        de: {
            home: 'Zur Startseite',
            back: 'Zurück',
            errors: {
                403: { title: 'Nicht erlaubt', text: 'Diese Seite kannst du nicht öffnen.' },
                404: { title: 'Seite nicht gefunden', text: 'Diese Seite gibt es nicht, oder sie wurde entfernt.' },
                419: {
                    title: 'Seite abgelaufen',
                    text: 'Die Seite war zu lange offen. Lade sie neu und versuch es noch einmal; nichts wurde gesendet.',
                },
                429: {
                    title: 'Zu viele Anfragen',
                    text: 'Das war gerade sehr oft. Warte eine Minute und versuch es noch einmal.',
                },
                500: {
                    title: 'Etwas ist schiefgegangen',
                    text: 'Das liegt an uns, und wir wissen Bescheid. Versuch es gleich noch einmal.',
                },
                503: {
                    title: 'Wartungsarbeiten',
                    text: 'NewsGeister wird gerade aktualisiert. Versuch es in ein paar Minuten noch einmal.',
                },
            },
            other: { title: 'Etwas ist schiefgegangen', text: 'Versuch es gleich noch einmal.' },
        },
    };

/** The title and text for an HTTP status, in the guest pages' language. */
export function useErrorText(status: number): ErrorText & { home: string; back: string } {
    const t = useTexts(texts);
    return { ...(t.errors[status] ?? t.other), home: t.home, back: t.back };
}

/**
 * The error pages (403, 404, 419, 429, 500, 503 and any other status), on the
 * page ground without a card: the status drawn as an animated scene in which
 * the logo's ghost and something that fits the error stand in for digits,
 * then the title, text and the ways out. The server's message is not shown,
 * it can be technical. With reduced motion the scene stands still.
 */
export function ErrorState({ status }: { status: number }) {
    const text = useErrorText(status);

    return (
        <section className="app-emptystate">
            <ErrorArt status={status} />
            <h1 className="title-page app-emptystate__title">{text.title}</h1>
            <p className="body ng-soft app-emptystate__text">{text.text}</p>
            <div className="app-buttons app-emptystate__actions">
                <Button variant="primary" href="/">
                    {text.home}
                </Button>
                <Button onClick={() => window.history.back()}>{text.back}</Button>
            </div>
        </section>
    );
}

const offlineTexts = {
    en: {
        title: 'You’re offline',
        text: 'NewsGeister needs a connection to load this page. It loads by itself once you’re back online.',
        retry: 'Try again',
    },
    de: {
        title: 'Du bist offline',
        text: 'NewsGeister braucht eine Verbindung, um diese Seite zu laden. Sie lädt von selbst, sobald du wieder online bist.',
        retry: 'Noch einmal versuchen',
    },
};

/** The Offline page's title, in the page's language. */
export function useOfflineTitle(): string {
    return useTexts(offlineTexts).title;
}

/**
 * The Offline page, which the service worker shows when a page can't be
 * loaded: the ghost holding a plug pulled from its socket, then the title, text and a
 * button that tries again. The page also tries again by itself once the
 * browser is back online.
 */
export function OfflineState() {
    const t = useTexts(offlineTexts);

    return (
        <section className="app-emptystate">
            <svg className="app-errorart" aria-hidden="true" width={360} height={204} viewBox="0 0 300 170">
                <path className="app-emptystand__floor" d="M16 160h268" strokeWidth="3" strokeLinecap="round" />
                <path
                    className="app-errorart__frame"
                    d="M16 158c24 0 30-26 42-26"
                    strokeWidth="4"
                    strokeLinecap="round"
                />
                <rect className="app-errorart__solid" x={58} y={120} width={28} height={24} />
                <rect className="app-errorart__hole" x={80} y={125} width={6} height={4} />
                <rect className="app-errorart__hole" x={80} y={135} width={6} height={4} />
                <path
                    className="app-errorart__speed"
                    d="M93 114l3-8M93 150l3 8"
                    strokeWidth="3"
                    strokeLinecap="round"
                />
                <g className="app-emptystand__ghost">
                    <path
                        className="app-errorart__frame"
                        d="M176 129c-12 18-30 20-46 4"
                        strokeWidth="4"
                        strokeLinecap="round"
                    />
                    <rect className="app-errorart__solid" x={112} y={122} width={20} height={20} />
                    <path
                        className="app-errorart__frame"
                        d="M112 127h-10M112 137h-10"
                        strokeWidth="4"
                        strokeLinecap="round"
                    />
                    <Ghost x={210} y={BASELINE + 2} scale={0.85} eyes="aside" />
                </g>
            </svg>
            <h1 className="title-page app-emptystate__title">{t.title}</h1>
            <p className="body ng-soft app-emptystate__text">{t.text}</p>
            <div className="app-buttons app-emptystate__actions">
                <Button variant="primary" onClick={() => window.location.reload()}>
                    {t.retry}
                </Button>
            </div>
        </section>
    );
}

/* The scene is 300 × 170 units: three glyph slots centred at x 70, 150 and
   230 on a baseline at y 150, above a floor line. */
const SLOTS = [70, 150, 230];
const BASELINE = 150;

function ErrorArt({ status }: { status: number }) {
    const stripes = useId();
    const digits = String(status).split('');

    let scene: ReactNode;
    switch (status) {
        case 404:
            scene = (
                <>
                    <Digit x={SLOTS[0]}>4</Digit>
                    <Ghost x={SLOTS[1]} y={BASELINE + 2} scale={0.85} floats look />
                    <g className="app-errorart__bob">
                        <g transform="translate(200 72) scale(0.6)">
                            <text className="app-errorart__aside display">?</text>
                        </g>
                    </g>
                    <Digit x={SLOTS[2]}>4</Digit>
                </>
            );
            break;
        case 403:
            scene = (
                <>
                    <Digit x={SLOTS[0]}>4</Digit>
                    <g className="app-errorart__peek">
                        <Ghost x={SLOTS[1] + 30} y={118} scale={0.5} />
                    </g>
                    <path
                        className="app-errorart__shackle"
                        d="M130 104V88a20 20 0 0 1 40 0v16"
                        strokeWidth="9"
                        strokeLinecap="round"
                    />
                    <rect className="app-errorart__solid" x={116} y={100} width={68} height={52} />
                    <path className="app-errorart__hole" d="M150 116a6 6 0 0 1 3 11.2V136h-6v-8.8A6 6 0 0 1 150 116z" />
                    <Digit x={SLOTS[2]}>3</Digit>
                </>
            );
            break;
        case 419:
            scene = (
                <>
                    <Digit x={SLOTS[0]}>4</Digit>
                    <g className="app-errorart__flip">
                        <path
                            className="app-errorart__glass"
                            d="M130 76h40l-20 37zM150 113l-20 37h40z"
                            strokeWidth="3"
                            strokeLinejoin="round"
                        />
                        <path className="app-errorart__sand" d="M139 86h22l-11 20zM150 128l-12 18h24z" />
                        <path
                            className="app-errorart__frame"
                            d="M122 74h56M122 152h56"
                            strokeWidth="7"
                            strokeLinecap="round"
                        />
                    </g>
                    <Ghost x={262} y={BASELINE} scale={0.55} eyes="closed" />
                    <Digit x={SLOTS[2]}>9</Digit>
                    <text className="app-errorart__zz caption" x={270} y={92}>
                        z
                    </text>
                    <text className="app-errorart__zz app-errorart__zz--late caption" x={280} y={82}>
                        z
                    </text>
                </>
            );
            break;
        case 429:
            scene = (
                <>
                    <Digit x={SLOTS[0]}>4</Digit>
                    <Digit x={SLOTS[1]}>2</Digit>
                    <Digit x={SLOTS[2]}>9</Digit>
                    <g className="app-errorart__dash">
                        <g className="app-errorart__dasher">
                            <path
                                className="app-errorart__speed"
                                d="M112 34h14M106 44h18M112 54h12"
                                strokeWidth="3"
                                strokeLinecap="round"
                            />
                            <Ghost x={150} y={64} scale={0.4} />
                        </g>
                    </g>
                </>
            );
            break;
        case 500:
            scene = (
                <>
                    <Digit x={SLOTS[0]}>5</Digit>
                    <g className="app-errorart__gear">
                        <circle
                            className="app-errorart__teeth"
                            cx={150}
                            cy={112}
                            r={34}
                            strokeWidth="10"
                            pathLength={28}
                            strokeDasharray="1 1"
                        />
                        <circle className="app-errorart__solid" cx={150} cy={112} r={30} />
                        <circle className="app-errorart__hole" cx={150} cy={112} r={10} />
                    </g>
                    <Ghost x={SLOTS[2]} y={BASELINE + 2} scale={0.85} floats eyes="aside" />
                </>
            );
            break;
        case 503:
            scene = (
                <>
                    <Digit x={SLOTS[0]}>5</Digit>
                    <Ghost x={SLOTS[1]} y={BASELINE - 4} scale={0.85} floats />
                    <pattern
                        id={stripes}
                        width="16"
                        height="16"
                        patternUnits="userSpaceOnUse"
                        patternTransform="skewX(-35)"
                    >
                        <rect className="app-errorart__stripe-light" width="16" height="16" />
                        <rect className="app-errorart__solid" width="8" height="16" />
                    </pattern>
                    <path className="app-errorart__frame" d="M116 134v18M184 134v18" strokeWidth="4" />
                    <rect
                        className="app-errorart__barrier"
                        x={102}
                        y={118}
                        width={96}
                        height={18}
                        fill={`url(#${stripes})`}
                        strokeWidth="3"
                    />
                    <circle className="app-errorart__lamp" cx={110} cy={110} r={6} strokeWidth="2" />
                    <Digit x={SLOTS[2]}>3</Digit>
                </>
            );
            break;
        default: {
            const step = 64;
            const start = 130 - ((digits.length - 1) * step) / 2;
            scene = (
                <>
                    {digits.map((d, i) => (
                        <Digit key={i} x={start + i * step}>
                            {d}
                        </Digit>
                    ))}
                    <Ghost x={start + digits.length * step - 6} y={BASELINE} scale={0.5} floats />
                </>
            );
        }
    }

    return (
        <svg className="app-errorart" aria-hidden="true" width={360} height={204} viewBox="0 0 300 170">
            <path className="app-emptystand__floor" d="M16 160h268" strokeWidth="3" strokeLinecap="round" />
            {scene}
        </svg>
    );
}

function Digit({ x, children }: { x: number; children: string }) {
    return (
        <g transform={`translate(${x} ${BASELINE}) scale(1.7)`}>
            <text className="app-errorart__digit display" textAnchor="middle">
                {children}
            </text>
        </g>
    );
}

/**
 * The logo's ghost without its newspaper, standing with its bottom centre on
 * (x, y). `eyes`: open and looking ahead, looking aside at what went wrong,
 * or closed (asleep).
 */
function Ghost({
    x,
    y,
    scale,
    floats,
    look,
    eyes = 'open',
}: {
    x: number;
    y: number;
    scale: number;
    floats?: boolean;
    look?: boolean;
    eyes?: 'open' | 'aside' | 'closed';
}) {
    const shift = eyes === 'aside' ? -6 : 0;
    return (
        <g className={floats ? 'app-emptystand__ghost' : undefined}>
            <g transform={`translate(${x - 60 * scale} ${y - 115 * scale}) scale(${scale})`}>
                <path className="ng-logo__body" d="M20 60a40 40 0 0 1 80 0v55l-13-10-13 10-14-10-14 10-13-10-13 10z" />
                {eyes === 'closed' ? (
                    <path
                        className="app-errorart__sleep"
                        d="M41 53a7 7 0 0 0 14 0M65 53a7 7 0 0 0 14 0"
                        strokeWidth="4"
                        strokeLinecap="round"
                    />
                ) : (
                    <g className={look ? 'app-emptystand__eyes' : undefined}>
                        <circle className="ng-logo__eye" cx={48 + shift} cy="52" r="7" />
                        <circle className="ng-logo__eye" cx={72 + shift} cy="52" r="7" />
                    </g>
                )}
                <circle className="ng-logo__hand" cx="20" cy="88" r="6" strokeWidth="2" />
                <circle className="ng-logo__hand" cx="100" cy="88" r="6" strokeWidth="2" />
            </g>
        </g>
    );
}
