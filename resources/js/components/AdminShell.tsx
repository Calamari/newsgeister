import { Logo } from '@ds';
import { Head, Link, usePage } from '@inertiajs/react';
import type { ReactNode } from 'react';

import { Notice } from './Notice';

interface Props {
    /** The browser title; " · Admin" is added. */
    title: string;
    children?: ReactNode;
}

/**
 * The frame of the operator screens under /admin. It looks like the design
 * system's AppShell but carries no person, feed visibility or SideNav: admin is
 * one area, used by whoever runs the instance.
 */
export function AdminShell({ title, children }: Props) {
    const { toast } = usePage().flash;

    return (
        <div className="ng-shell">
            <Head title={`${title} · Admin`} />
            <div className="ng-shell__inner">
                <header className="ng-shell__header">
                    <Link className="ng-shell__home" href="/admin/sources">
                        <Logo />
                    </Link>
                    <div className="ng-shell__user table">
                        <span className="ng-shell__vis">Admin</span>
                    </div>
                </header>
                <div className="ng-shell__body">
                    <main className="ng-shell__main app-stack">
                        {typeof toast === 'string' && <Notice>{toast}</Notice>}
                        {children}
                    </main>
                </div>
            </div>
        </div>
    );
}
