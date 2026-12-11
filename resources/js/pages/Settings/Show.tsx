import { Button, Card, Checkbox, OptionCard, PageHeader, SelectField, Slider, TextField } from '@ds';
import { useForm } from '@inertiajs/react';
import { useEffect } from 'react';
import type { FormEvent } from 'react';

import { HandleField } from '../../components/HandleField';
import { CardHeading } from '../../components/Layout';
import { UserShell } from '../../components/UserShell';

interface Settings {
    handle: string;
    factsMin: number;
    hypeMax: number;
    aiMax: number;
    showWhyEverywhere: boolean;
    summaryLanguage: string;
    summaryLength: string;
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
    plan: string;
}

const providerNames: Record<string, string> = { google: 'Google', github: 'GitHub', microsoft: 'Microsoft' };

export default function Show({ email, pendingEmail, emailCheck, settings, languages, plan }: Props) {
    const form = useForm<Settings>(settings);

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
                            <div className="app-stack">
                                <p className="body ng-soft">
                                    You are on <span className="body-strong">{plan === 'free' ? 'Free' : plan}</span>:
                                    every feature of this first version, with ads later on.
                                </p>
                                <p className="body ng-soft">
                                    The private plan will add no ads, more presentation styles and a private feed.
                                </p>
                                <div>
                                    <Button disabled>Go ad-free · Coming soon</Button>
                                </div>
                            </div>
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
                        <Card>
                            <CardHeading>Presentation</CardHeading>
                            <div className="app-options">
                                <OptionCard name="presentation" title="Mosaic tiles" description="Current" selected />
                                <OptionCard name="presentation" title="Even grid" locked />
                                <OptionCard name="presentation" title="Compact list" locked />
                            </div>
                        </Card>
                    </div>
                </div>
            </form>
            {/* The email fields sit in the settings form's layout but belong to this one (their form attribute). */}
            <EmailForm />
        </UserShell>
    );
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
        change.post('/settings/email', { preserveScroll: true, onSuccess: () => change.reset() });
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
