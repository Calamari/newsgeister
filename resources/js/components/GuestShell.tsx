import { Logo } from '@ds';
import { Head, Link, usePage } from '@inertiajs/react';
import type { ReactNode } from 'react';

import { useLocale, useTexts } from '../lib/i18n';
import type { SharedProps } from '../types/app';
import { Footer } from './Footer';
import { ConnectionNotice } from './ConnectionNotice';
import { Notice } from './Notice';

interface Props {
    /** The browser title. */
    title: string;
    /** A wider column, for the landing page and the legal pages. */
    wide?: boolean;
    /** The Offline page: only the logo, without links that need the server. */
    offline?: boolean;
    /**
     * The sign-in and sign-up screens: on small screens the logo sits centred
     * without the links or the rule, the heading is centred and the form
     * loses its card.
     */
    auth?: boolean;
    children?: ReactNode;
}

const texts = {
    en: { signIn: 'Sign in', signUp: 'Sign up', stream: 'Your stream', account: 'Account' },
    de: { signIn: 'Anmelden', signUp: 'Registrieren', stream: 'Dein Stream', account: 'Konto' },
};

/**
 * The frame of the screens for people who are not signed in (and of the
 * legal pages for everyone): the logo, sign in and sign up links (or the way
 * back to the stream), one narrow column and the Footer with the language
 * switch. It reuses the AppShell classes without the SideNav and handle,
 * which a guest doesn't have.
 */
export function GuestShell({ title, wide, offline, auth, children }: Props) {
    const { url, flash, props } = usePage();
    const path = url.split('?')[0];
    const t = useTexts(texts);
    const locale = useLocale();
    // Error pages can render without the shared props.
    const signedIn = (props.auth as SharedProps['auth'] | undefined)?.user != null;

    return (
        <div className="ng-shell">
            <Head title={title} />
            <div className="ng-shell__inner">
                <header className={auth ? 'ng-shell__header app-authhead' : 'ng-shell__header'}>
                    {offline ? (
                        <span className="ng-shell__home">
                            <Logo />
                        </span>
                    ) : (
                        <Link className="ng-shell__home" href={signedIn ? '/stream' : '/'}>
                            <Logo />
                        </Link>
                    )}
                    {!offline && (
                        <nav className="app-guestnav nav" aria-label={t.account} lang={locale}>
                            {signedIn && (
                                <Link className="app-link" href="/stream">
                                    {t.stream}
                                </Link>
                            )}
                            {!signedIn && path !== '/login' && (
                                <Link className="app-link" href="/login">
                                    {t.signIn}
                                </Link>
                            )}
                            {!signedIn && path !== '/register' && (
                                <Link className="app-link" href="/register">
                                    {t.signUp}
                                </Link>
                            )}
                        </nav>
                    )}
                </header>
                <main
                    className={['app-guest', wide && 'app-guest--wide', auth && 'app-auth'].filter(Boolean).join(' ')}
                >
                    {!offline && <ConnectionNotice />}
                    {typeof flash.toast === 'string' && <Notice>{flash.toast}</Notice>}
                    {children}
                </main>
                {!offline && <Footer />}
            </div>
        </div>
    );
}
