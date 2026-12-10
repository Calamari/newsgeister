import { Logo } from '@ds';
import { Head, Link, usePage } from '@inertiajs/react';
import type { ReactNode } from 'react';

import { Notice } from './Notice';

interface Props {
    /** The browser title. */
    title: string;
    /** A wider column, for the landing page. */
    wide?: boolean;
    children?: ReactNode;
}

/**
 * The frame of the screens for people who are not signed in: the logo, a sign
 * in or sign up link, and one narrow column. It reuses the AppShell classes
 * without the SideNav and handle, which a guest doesn't have.
 */
export function GuestShell({ title, wide, children }: Props) {
    const { url, flash } = usePage();
    const path = url.split('?')[0];

    return (
        <div className="ng-shell">
            <Head title={title} />
            <div className="ng-shell__inner">
                <header className="ng-shell__header">
                    <Link className="ng-shell__home" href="/">
                        <Logo />
                    </Link>
                    <nav className="app-guestnav nav" aria-label="Account">
                        {path !== '/login' && (
                            <Link className="app-link" href="/login">
                                Sign in
                            </Link>
                        )}
                        {path !== '/register' && (
                            <Link className="app-link" href="/register">
                                Sign up
                            </Link>
                        )}
                    </nav>
                </header>
                <main className={wide ? 'app-guest app-guest--wide' : 'app-guest'}>
                    {typeof flash.toast === 'string' && <Notice>{flash.toast}</Notice>}
                    {children}
                </main>
            </div>
        </div>
    );
}
