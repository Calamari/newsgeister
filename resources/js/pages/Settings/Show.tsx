import { Button, Card, Checkbox, OptionCard, PageHeader, SegmentedControl, SelectField, Slider, TextField } from '@ds';
import { router, useForm } from '@inertiajs/react';
import { useEffect, useState } from 'react';
import type { FormEvent } from 'react';

import { DigestFields, browserTimezone } from '../../components/Digest';
import type { DigestChoice } from '../../components/Digest';
import { HandleField } from '../../components/HandleField';
import { PlanBox, UNPAID_CHECKOUT } from '../../components/PlanBox';
import type { CheckoutReturn } from '../../components/PlanBox';
import { HandleAvatar } from '../../components/HandleAvatar';
import { CardHeading } from '../../components/Layout';
import { TextLink } from '../../components/TextLink';
import { UserShell } from '../../components/UserShell';
import type { BillingView } from '../../types/billing';
import type { Person } from '../../types/social';
import type { Presentation } from '../../types/stream';

interface Settings {
    handle: string;
    factsMin: number;
    hypeMax: number;
    aiMax: number;
    showWhyEverywhere: boolean;
    summaryLanguage: string;
    summaryLength: string;
    recommendPublic: boolean;
    /** The stored choice; empty until one is picked (Mosaic). */
    presentation: Presentation | '';
    digest: DigestChoice;
}

interface DigestView extends DigestChoice {
    /** False until the person answered the stream's offer or saved this section. */
    asked: boolean;
    /** When the next one comes ("tomorrow at 07:00"), empty while off. */
    next: string;
    suppressed: string;
    entitled: boolean;
}

interface EmailCheck {
    password: boolean;
    provider?: string;
    confirmed: boolean;
}

interface Props {
    email: string;
    pendingEmail: string | null;
    emailCheck: EmailCheck;
    settings: Settings;
    languages: { value: string; label: string }[];
    plan: 'free' | 'paid';
    entitlements: {
        recipientsOnly: boolean;
        friendsFeed: boolean;
        presentations: Presentation[];
        agentMessages: number;
    };
    agentCaps: { free: number; paid: number };
    /** The style the stream shows: the chosen one if the plan includes it, else Mosaic. */
    presentation: Presentation;
    billing: BillingView;
    blocked: Person[];
    digest: DigestView;
    /** The digest's times, 05:00 to 11:00 every half hour. */
    digestTimes: string[];
    dataExport: ExportView;
    /** False for an account made with a provider: deleting it is confirmed by email. */
    hasPassword: boolean;
}

interface ExportView {
    /** Empty when there is none; "expired" once its file is gone. */
    status: '' | 'pending' | 'ready' | 'failed' | 'expired';
    createdAt: string | null;
    expiresAt: string | null;
    url: string;
    nextAt: string | null;
}

const presentationStyles: {
    value: Presentation;
    title: string;
    description: string;
}[] = [
    {
        value: 'mosaic',
        title: 'Mosaic tiles',
        description: 'Blocks of seven, the best story largest',
    },
    {
        value: 'grid',
        title: 'Even grid',
        description: 'Every story the same size',
    },
    {
        value: 'list',
        title: 'Compact list',
        description: 'One line and the signals per story',
    },
];

const presentationTitle = (value: Presentation) =>
    presentationStyles.find((style) => style.value === value)?.title ?? 'Mosaic tiles';

/** After Mollie's checkout, Settings asks for the plan every two seconds, for two minutes at most. */
const FINISH_POLL_MS = 2000;
const FINISH_TRIES = 60;

const providerNames: Record<string, string> = {
    google: 'Google',
    github: 'GitHub',
    microsoft: 'Microsoft',
};

export default function Show({
    email,
    pendingEmail,
    emailCheck,
    settings,
    languages,
    plan,
    entitlements,
    agentCaps,
    presentation,
    billing,
    blocked,
    digest,
    digestTimes,
    dataExport,
    hasPassword,
}: Props) {
    const form = useForm<Settings>({
        ...settings,
        digest: {
            enabled: digest.enabled,
            time: digest.time,
            weekdaysOnly: digest.weekdaysOnly,
            stories: digest.stories,
            timezone: digest.timezone,
        },
    });
    const errors = form.errors as Record<string, string | undefined>;
    const chosen: Presentation = form.data.presentation || 'mosaic';
    const checkout = useFinishingUpgrade(plan, billing);

    // Before a timezone is saved, the digest starts in this browser's.
    useEffect(() => {
        if (!form.data.digest.timezone) {
            form.setData('digest', { ...form.data.digest, timezone: browserTimezone() || 'UTC' });
        }
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, []);

    function submit(event: FormEvent) {
        event.preventDefault();
        form.put('/settings', { preserveScroll: true });
    }

    return (
        <UserShell title="Settings" area="settings">
            <form onSubmit={submit} className="app-stack">
                <PageHeader
                    title="Settings"
                    subtitle="Your handle and how stories are ranked and summarised"
                    actions={
                        <Button type="submit" variant="primary" disabled={form.processing}>
                            Save changes
                        </Button>
                    }
                />
                <div className="app-columns">
                    <div className="app-stack">
                        <Card>
                            <CardHeading>Profile</CardHeading>
                            <div className="app-stack">
                                <HandleField
                                    initial={settings.handle}
                                    error={form.errors.handle}
                                    hint="Others see only your handle. After a change, the old one stays yours for 90 days."
                                    onValueChange={(value) => form.setData('handle', value)}
                                />
                                <EmailFields email={email} pendingEmail={pendingEmail} check={emailCheck} />
                            </div>
                        </Card>
                        <Card id="plan">
                            <CardHeading>Plan</CardHeading>
                            <PlanBox plan={plan} billing={billing} agentCaps={agentCaps} checkout={checkout} />
                        </Card>
                        <Card id="recommendations">
                            <CardHeading>Recommendations</CardHeading>
                            <div className="app-stack app-stack--tight">
                                {plan === 'paid' ? (
                                    <>
                                        <SegmentedControl
                                            label="Who sees a new recommendation by default"
                                            options={[
                                                { value: 'public', label: 'Public' },
                                                {
                                                    value: 'private',
                                                    label: 'Only the people I send them to',
                                                },
                                            ]}
                                            value={form.data.recommendPublic ? 'public' : 'private'}
                                            onChange={(value) => form.setData('recommendPublic', value === 'public')}
                                        />
                                        <p className="meta ng-muted">
                                            The default of the recommend dialog; you choose again each time. Public ones
                                            are on your page,{' '}
                                            <TextLink href={`/@${settings.handle}/recommends`}>
                                                @{settings.handle}/recommends
                                            </TextLink>
                                            .
                                        </p>
                                    </>
                                ) : (
                                    <p className="body ng-soft">
                                        Your recommendations are public on{' '}
                                        <TextLink href={`/@${settings.handle}/recommends`}>
                                            @{settings.handle}/recommends
                                        </TextLink>
                                        . Friends see what you recommend, never what you read.
                                    </p>
                                )}
                            </div>
                        </Card>
                        <Card id="blocked">
                            <CardHeading>Blocked people</CardHeading>
                            {blocked.length === 0 ? (
                                <p className="body ng-muted">
                                    Nobody. Someone you block can't find you, see your page or send you anything, and
                                    you don't see them.
                                </p>
                            ) : (
                                <ul className="app-picks">
                                    {blocked.map((p) => (
                                        <li key={p.id} className="app-pick">
                                            <HandleAvatar handle={p.handle} size="sm" />
                                            <span className="app-lines body">@{p.handle}</span>
                                            <Button
                                                size="sm"
                                                type="button"
                                                onClick={() =>
                                                    router.delete(`/blocks/${p.handle}`, {
                                                        preserveScroll: true,
                                                    })
                                                }
                                            >
                                                Unblock
                                            </Button>
                                        </li>
                                    ))}
                                </ul>
                            )}
                        </Card>
                    </div>
                    <div className="app-stack">
                        <Card>
                            <CardHeading>Ranking and signals</CardHeading>
                            <div className="app-stack">
                                <Slider
                                    label="Hide stories with facts below"
                                    value={form.data.factsMin}
                                    onChange={(value) => form.setData('factsMin', value)}
                                />
                                <Slider
                                    label="Turn down stories with hype above"
                                    value={form.data.hypeMax}
                                    onChange={(value) => form.setData('hypeMax', value)}
                                />
                                <Slider
                                    label="Hide stories with AI above"
                                    value={form.data.aiMax}
                                    onChange={(value) => form.setData('aiMax', value)}
                                />
                                {(form.errors.factsMin || form.errors.hypeMax || form.errors.aiMax) && (
                                    <p className="meta ng-muted">
                                        {form.errors.factsMin ?? form.errors.hypeMax ?? form.errors.aiMax}
                                    </p>
                                )}
                                <p className="meta ng-muted">
                                    With these settings a story needs facts of at least {form.data.factsMin}, is ranked
                                    lower once hype passes {form.data.hypeMax} and disappears when AI passes{' '}
                                    {form.data.aiMax}. Only AI values from the language model hide a story; values from
                                    the quick classifier show as "AI ?" and hide nothing. Stories that are not scored
                                    yet are shown and ranked by time.
                                </p>
                                <Checkbox
                                    label='Show "Why?" on every tile'
                                    checked={form.data.showWhyEverywhere}
                                    onChange={(event) => form.setData('showWhyEverywhere', event.target.checked)}
                                />
                            </div>
                        </Card>
                        <Card>
                            <CardHeading>Your rules</CardHeading>
                            <div className="app-stack app-stack--tight">
                                <p className="body ng-soft">
                                    Rules you make with the agent run before these limits. A rule that always shows
                                    stories wins over them.
                                </p>
                                <div>
                                    <Button href="/rules">See your rules</Button>
                                </div>
                            </div>
                        </Card>
                        <Card>
                            <CardHeading>Summaries</CardHeading>
                            <div className="app-fields">
                                <SelectField
                                    label="Language"
                                    options={languages}
                                    value={form.data.summaryLanguage}
                                    onChange={(event) => form.setData('summaryLanguage', event.target.value)}
                                />
                                <p className="meta ng-muted">Each story gets one line: what happened.</p>
                                <Checkbox
                                    label="Add a second line: why it matters"
                                    description="Coming soon"
                                    checked={false}
                                    disabled
                                    readOnly
                                />
                            </div>
                        </Card>
                        {digest.entitled && (
                            <Card id="digest">
                                <CardHeading>Morning digest</CardHeading>
                                <DigestFields
                                    value={form.data.digest}
                                    onChange={(value) => form.setData('digest', value)}
                                    times={digestTimes}
                                    next={digest.next}
                                    savedTimezone={digest.asked ? digest.timezone : ''}
                                    suppressed={digest.suppressed}
                                    errors={{
                                        enabled: errors['digest.enabled'],
                                        time: errors['digest.time'],
                                        stories: errors['digest.stories'],
                                        timezone: errors['digest.timezone'],
                                    }}
                                />
                            </Card>
                        )}
                        <Card id="presentation">
                            <CardHeading>Presentation</CardHeading>
                            <div className="app-stack app-stack--tight">
                                <div className="app-options">
                                    {presentationStyles.map((style) => {
                                        const allowed =
                                            entitlements.presentations.includes(style.value) ||
                                            style.value === settings.presentation;
                                        return (
                                            <OptionCard
                                                key={style.value}
                                                name="presentation"
                                                title={style.title}
                                                description={style.description}
                                                selected={chosen === style.value}
                                                locked={!allowed}
                                                onSelect={() => form.setData('presentation', style.value)}
                                            />
                                        );
                                    })}
                                </div>
                                {form.errors.presentation && (
                                    <p className="app-error meta">{form.errors.presentation}</p>
                                )}
                                {plan === 'free' ? (
                                    <p className="meta ng-muted">
                                        {presentation !== chosen
                                            ? `Your stream shows Mosaic tiles on Free; ${presentationTitle(chosen)} comes back when you upgrade again. `
                                            : 'Even grid and Compact list come with the paid plan. '}
                                        <a className="app-link app-underline" href="#plan">
                                            Upgrade
                                        </a>
                                    </p>
                                ) : (
                                    <p className="meta ng-muted">How the stream lays out its stories.</p>
                                )}
                            </div>
                        </Card>
                    </div>
                </div>
            </form>
            {/* The email fields sit in the settings form's layout but belong to this one (their form attribute). */}
            <EmailForm />
            <div className="app-columns">
                <div className="app-stack">
                    <DataExport view={dataExport} />
                </div>
                <div className="app-stack">
                    <AccountDeletion handle={settings.handle} hasPassword={hasPassword} />
                </div>
            </div>
        </UserShell>
    );
}

/**
 * Back from Mollie's checkout (?payment=return, paid or not) on the free
 * plan: the server queued one sync of the payment (once per checkout), so
 * the plan box says "Finishing your upgrade…" and reloads /settings every
 * two seconds, which reads the stored rows only, until the plan is paid or
 * the checkout ended unpaid. ?payment=return is dropped from the address at
 * once, so neither the polling nor a reload asks again. After two minutes
 * it stops and says so.
 */
function useFinishingUpgrade(plan: 'free' | 'paid', billing: BillingView): CheckoutReturn {
    const [returned] = useState(
        () => typeof window !== 'undefined' && new URLSearchParams(window.location.search).get('payment') === 'return',
    );
    const [tries, setTries] = useState(0);
    const unpaid = returned && plan === 'free' && UNPAID_CHECKOUT.includes(billing.lastCheckout);
    const waiting = returned && plan === 'free' && !unpaid && billing.enabled;
    const stopped = tries >= FINISH_TRIES;

    useEffect(() => {
        if (!waiting || stopped) {
            return;
        }
        const timer = window.setTimeout(() => {
            router.visit('/settings', {
                only: ['plan', 'billing', 'entitlements', 'presentation'],
                preserveState: true,
                preserveScroll: true,
                replace: true,
                onFinish: () => setTries((n) => n + 1),
            });
        }, FINISH_POLL_MS);
        return () => window.clearTimeout(timer);
    }, [waiting, stopped, tries]);

    useEffect(() => {
        if (returned) {
            // Drop ?payment=return at once: the polling and a reload read the stored state only.
            window.history.replaceState(window.history.state, '', '/settings#plan');
        }
    }, [returned]);

    return { waiting, stopped, unpaid };
}

const EMAIL_FORM = 'email-change';

function EmailForm() {
    return <form id={EMAIL_FORM} hidden />;
}

/** The email and how to change it: a link goes to the new address, the current one stays until it is opened. */
function EmailFields({
    email,
    pendingEmail,
    check,
}: {
    email: string;
    pendingEmail: string | null;
    check: EmailCheck;
}) {
    const change = useForm({ email: '', current_password: '' });
    const provider = providerNames[check.provider ?? ''] ?? 'your provider';

    function submit(event: Event) {
        event.preventDefault();
        change.post('/settings/email', {
            preserveScroll: true,
            onSuccess: () => change.reset(),
        });
    }

    useEffect(() => {
        const element = document.getElementById(EMAIL_FORM);
        element?.addEventListener('submit', submit);
        return () => element?.removeEventListener('submit', submit);
    });

    return (
        <div className="app-stack">
            <p className="body ng-soft">
                Email: <span className="body-strong">{email}</span>. Never shown to other people.
                {pendingEmail && (
                    <>
                        {' '}
                        We&apos;ve sent a link to <span className="body-strong">{pendingEmail}</span>; your address
                        changes when you open it.
                    </>
                )}
            </p>
            <TextField
                label="New email"
                name="email"
                type="email"
                autoComplete="email"
                form={EMAIL_FORM}
                value={change.data.email}
                onChange={(event) => change.setData('email', event.target.value)}
                hint={change.errors.email}
            />
            {check.password ? (
                <TextField
                    label="Current password"
                    name="current_password"
                    type="password"
                    autoComplete="current-password"
                    form={EMAIL_FORM}
                    value={change.data.current_password}
                    onChange={(event) => change.setData('current_password', event.target.value)}
                    hint={change.errors.current_password ?? 'We ask for it before your email changes.'}
                />
            ) : (
                !check.confirmed && (
                    <p className="meta ng-muted">
                        Your account has no password, so sign in with {provider} again first.{' '}
                        <a className="app-link" href="/settings/email/confirmation">
                            Sign in with {provider}
                        </a>
                    </p>
                )
            )}
            <div>
                <Button
                    type="submit"
                    form={EMAIL_FORM}
                    disabled={change.processing || (!check.password && !check.confirmed)}
                >
                    Change email
                </Button>
            </div>
        </div>
    );
}

function formatTime(iso: string | null): string {
    return iso ? new Date(iso).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' }) : '';
}

/** "Download my data": a ZIP of JSON files, built in the background, linked by email for 7 days. */
function DataExport({ view }: { view: ExportView }) {
    const request = useForm({});
    const errors = request.errors as Record<string, string | undefined>;

    function submit(event: FormEvent) {
        event.preventDefault();
        request.post('/settings/exports', { preserveScroll: true });
    }

    return (
        <Card id="data">
            <form onSubmit={submit} className="app-stack app-stack--tight">
                <CardHeading>Your data</CardHeading>
                <p className="body ng-soft">
                    Download everything NewsGeister keeps about you: a ZIP of JSON files with a README. We email you a
                    link when it&apos;s ready; it works for 7 days, signed in. Other people appear by handle only.
                </p>
                {view.status === 'pending' && (
                    <p className="meta ng-muted">
                        Your export is being put together. The email follows in a few minutes.
                    </p>
                )}
                {view.status === 'ready' && (
                    <p className="meta ng-muted">
                        Your export from {formatTime(view.createdAt)} is ready until {formatTime(view.expiresAt)}.{' '}
                        <a className="app-link app-underline" href={view.url}>
                            Download it
                        </a>
                    </p>
                )}
                {view.status === 'expired' && (
                    <p className="meta ng-muted">Your last export expired and was deleted.</p>
                )}
                {view.nextAt && (
                    <p className="meta ng-muted">You can ask for a new one after {formatTime(view.nextAt)}.</p>
                )}
                {errors.export && <p className="app-error meta">{errors.export}</p>}
                <div>
                    <Button type="submit" disabled={request.processing || view.nextAt !== null}>
                        Download my data
                    </Button>
                </div>
            </form>
        </Card>
    );
}

/** "Delete my account": type the handle and the password, or confirm by email without a password. */
function AccountDeletion({ handle, hasPassword }: { handle: string; hasPassword: boolean }) {
    const form = useForm({ handle: '', password: '' });
    const ready = form.data.handle.replace(/^@/, '').toLowerCase() === handle.toLowerCase();

    function submit(event: FormEvent) {
        event.preventDefault();
        form.post('/settings/deletion', { preserveScroll: true, onSuccess: () => form.reset() });
    }

    return (
        <Card id="delete">
            <form onSubmit={submit} className="app-stack app-stack--tight">
                <CardHeading>Delete my account</CardHeading>
                <p className="body ng-soft">
                    This deletes your account and everything in it at once: sources, rules, votes, saved stories,
                    history, friends, recommendations, comments, invites and agent conversations. It can&apos;t be
                    undone. Receipts stay for the tax office without your name, and your handle stays blocked for 90
                    days. Download your data first if you want a copy.
                </p>
                <TextField
                    label={`Type your handle, ${handle}, to confirm`}
                    name="handle"
                    autoComplete="off"
                    value={form.data.handle}
                    onChange={(event) => form.setData('handle', event.target.value)}
                    hint={form.errors.handle}
                />
                {hasPassword ? (
                    <TextField
                        label="Password"
                        name="password"
                        type="password"
                        autoComplete="current-password"
                        value={form.data.password}
                        onChange={(event) => form.setData('password', event.target.value)}
                        hint={form.errors.password}
                    />
                ) : (
                    <p className="meta ng-muted">
                        Your account has no password: we email you a link to confirm, valid for an hour.
                    </p>
                )}
                <div>
                    <Button type="submit" variant="danger" disabled={form.processing || !ready}>
                        {hasPassword ? 'Delete my account' : 'Email me the link'}
                    </Button>
                </div>
            </form>
        </Card>
    );
}
