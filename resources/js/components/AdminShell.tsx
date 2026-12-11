import { Logo } from '@ds';
import { Head, Link, usePage } from '@inertiajs/react';
import type { ReactNode } from 'react';

import { Footer } from './Footer';
import { Notice } from './Notice';
import { usePhoneNav } from './PhoneNav';

interface Props {
    /** The browser title; " · Admin" is added. */
    title: string;
    children?: ReactNode;
}

const areas = [
    { href: '/admin', label: 'Overview' },
    { href: '/admin/sources', label: 'Sources' },
    { href: '/admin/eval', label: 'Eval' },
    { href: '/admin/eval/runs', label: 'Runs' },
    { href: '/admin/labels', label: 'Labels' },
    { href: '/admin/costs', label: 'Costs' },
    { href: '/admin/reports', label: 'Reports' },
    { href: '/admin/people', label: 'People' },
    { href: '/admin/jobs', label: 'Jobs' },
];

/** The area of the admin a URL belongs to: the longest matching prefix (Overview only for /admin itself). */
function activeArea(url: string): string {
    const path = url.split('?')[0];
    const matches = areas.filter(
        (area) => path === area.href || (area.href !== '/admin' && path.startsWith(`${area.href}/`)),
    );

    return matches.sort((a, b) => b.href.length - a.href.length)[0]?.href ?? '';
}

/**
 * The frame of the operator screens under /admin. It looks like the design
 * system's AppShell but carries no person, feed visibility or SideNav: the
 * admin areas are a row of links in the header, used by whoever runs the instance.
 */
export function AdminShell({ title, children }: Props) {
    const { url, flash } = usePage();
    const active = activeArea(url);
    const phone = usePhoneNav();

    return (
        <div className="ng-shell">
            <Head title={`${title} · Admin`} />
            <div className="ng-shell__inner">
                <header className="ng-shell__header">
                    <Link className="ng-shell__home" href="/admin">
                        <Logo />
                    </Link>
                    {phone.panel({
                        layout: 'row',
                        children: (
                            <nav className="app-adminnav nav" aria-label="Admin areas">
                                {areas.map((area) => (
                                    <Link
                                        key={area.href}
                                        className="app-link"
                                        href={area.href}
                                        aria-current={area.href === active ? 'page' : undefined}
                                    >
                                        {area.label}
                                    </Link>
                                ))}
                            </nav>
                        ),
                    })}
                    <div className="ng-shell__user table">
                        {phone.button}
                        <span className="ng-shell__vis">Admin</span>
                    </div>
                </header>
                <div className="ng-shell__body">
                    <main className="ng-shell__main app-stack">
                        {typeof flash.toast === 'string' && <Notice>{flash.toast}</Notice>}
                        {children}
                    </main>
                </div>
                <Footer />
            </div>
        </div>
    );
}
