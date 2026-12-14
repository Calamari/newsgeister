import { Button, Card, Checkbox, OptionCard, PageHeader, SegmentedControl, SelectField, Slider } from '@ds';
import { router, useForm } from '@inertiajs/react';
import { useEffect, useState } from 'react';
import type { FormEvent } from 'react';

import { DigestFields, browserTimezone } from '../../components/Digest';
import type { DigestChoice } from '../../components/Digest';
import { HandleField } from '../../components/HandleField';
import { PlanBox, UNPAID_CHECKOUT } from '../../components/PlanBox';
import type { CheckoutReturn } from '../../components/PlanBox';
import { HandleAvatar } from '../../components/HandleAvatar';
import { AccountDeletion, DataExport } from '../../components/AccountData';
import type { ExportView } from '../../components/AccountData';
import { CardHeading } from '../../components/Layout';
import { NoticeBox } from '../../components/Notice';
import { TextLink } from '../../components/TextLink';
import { UserShell } from '../../components/UserShell';
import type { BillingView } from '../../types/billing';
import type { Person } from '../../types/social';
import type { Presentation } from '../../types/stream';
import { TextInput } from '../../components/TextInput';
import { useTexts } from '../../lib/i18n';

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
    /** The digest's times, every half hour of the day. */
    digestTimes: string[];
    dataExport: ExportView;
    /** False for an account made with a provider: deleting it is confirmed by email. */
    hasPassword: boolean;
    /** The mail provider reported the address as a hard bounce: only password and verification links are sent to it. */
    emailBounces: boolean;
}

const texts = {
    en: {
        styles: {
            mosaic: { title: 'Mosaic tiles', description: 'Blocks of seven, the best story largest' },
            grid: { title: 'Even grid', description: 'Every story the same size' },
            list: { title: 'Compact list', description: 'One line and the signals per story' },
        } as Record<Presentation, { title: string; description: string }>,
        title: 'Settings',
        subtitle: 'Your handle and how stories are ranked and summarised',
        save: 'Save changes',
        profile: 'Profile',
        handleHint: 'Others see only your handle. After a change, the old one stays yours for 90 days.',
        plan: 'Plan',
        recommendations: 'Recommendations',
        whoSees: 'Who sees a new recommendation by default',
        public: 'Public',
        private: 'Only the people I send them to',
        defaultNote: 'The default of the recommend dialog; you choose again each time. Public ones are on your page,',
        publicOn: 'Your recommendations are public on',
        friendsSee: '. Friends see what you recommend, never what you read.',
        blocked: 'Blocked people',
        nobody: 'Nobody. Someone you block can’t find you, see your page or send you anything, and you don’t see them.',
        unblock: 'Unblock',
        ranking: 'Ranking and signals',
        factsBelow: 'Hide stories with facts below',
        hypeAbove: 'Turn down stories with hype above',
        aiAbove: 'Hide stories with AI above',
        limits: (facts: number, hype: number, ai: number) =>
            `With these settings a story needs facts of at least ${facts}, is ranked lower once hype passes ${hype} and disappears when AI passes ${ai}. Only AI values from the language model hide a story; values from the quick classifier show as “AI ?” and hide nothing. Stories that are not scored yet are shown and ranked by time.`,
        whyEverywhere: 'Show “Why?” on every tile',
        yourRules: 'Your rules',
        rulesText:
            'Rules you make with the agent run before these limits. A rule that always shows stories wins over them.',
        seeRules: 'See your rules',
        summaries: 'Summaries',
        emailLanguage: 'Email language',
        emailLanguageHint: 'For the Digest and the other emails we send you.',
        oneLine: 'Each story gets one line, in the language of the article: what happened.',
        secondLine: 'Add a second line: why it matters',
        comingSoon: 'Coming soon',
        digest: 'The Digest',
        presentation: 'Presentation',
        backOnUpgrade: (title: string) =>
            `Your stream shows Mosaic tiles on Free; ${title} comes back when you upgrade again. `,
        paidStyles: 'Even grid and Compact list come with the paid plan. ',
        upgrade: 'Upgrade',
        layout: 'How the stream lays out its stories.',
        bounces: 'Your email bounces',
        tryAgain: 'Try my address again',
        bouncesText: (email: string) =>
            `Email to ${email} comes back as undeliverable, so we stopped sending to it, The Digest included. Password reset and verification links still go out. Change your address below, or once it takes email again, tell us to try again.`,
        yourProvider: 'your provider',
        email: 'Email:',
        neverShown: '. Never shown to other people.',
        sentTo: 'We’ve sent a link to',
        changesWhen: '; your address changes when you open it.',
        newEmail: 'New email',
        currentPassword: 'Current password',
        passwordHint: 'We ask for it before your email changes.',
        noPassword: (provider: string) => `Your account has no password, so sign in with ${provider} again first.`,
        signInWith: (provider: string) => `Sign in with ${provider}`,
        changeEmail: 'Change email',
    },
    de: {
        styles: {
            mosaic: { title: 'Mosaik-Kacheln', description: 'Siebenerblöcke, der beste Artikel am größten' },
            grid: { title: 'Gleichmäßiges Raster', description: 'Jeder Artikel gleich groß' },
            list: { title: 'Kompakte Liste', description: 'Eine Zeile und die Signale pro Artikel' },
        } as Record<Presentation, { title: string; description: string }>,
        title: 'Einstellungen',
        subtitle: 'Dein Handle und wie Artikel sortiert und zusammengefasst werden',
        save: 'Änderungen speichern',
        profile: 'Profil',
        handleHint:
            'Andere sehen nur deinen Handle. Nach einer Änderung bleibt der alte 90 Tage lang für dich reserviert.',
        plan: 'Tarif',
        recommendations: 'Empfehlungen',
        whoSees: 'Wer eine neue Empfehlung standardmäßig sieht',
        public: 'Öffentlich',
        private: 'Nur die Menschen, an die ich sie schicke',
        defaultNote:
            'Die Voreinstellung des Empfehlen-Dialogs; du wählst jedes Mal neu. Öffentliche stehen auf deiner Seite',
        publicOn: 'Deine Empfehlungen sind öffentlich auf',
        friendsSee: '. Freunde sehen, was du empfiehlst, nie, was du liest.',
        blocked: 'Blockierte Menschen',
        nobody: 'Niemand. Wer blockiert ist, kann dich nicht finden, deine Seite nicht sehen und dir nichts schicken, und du siehst die Person nicht.',
        unblock: 'Blockierung aufheben',
        ranking: 'Sortierung und Signale',
        factsBelow: 'Artikel mit Fakten unter diesem Wert ausblenden',
        hypeAbove: 'Artikel mit Hype über diesem Wert herabstufen',
        aiAbove: 'Artikel mit KI über diesem Wert ausblenden',
        limits: (facts: number, hype: number, ai: number) =>
            `Mit diesen Einstellungen braucht ein Artikel Fakten von mindestens ${facts}, rutscht nach unten, sobald Hype ${hype} übersteigt, und verschwindet, wenn KI ${ai} übersteigt. Nur KI-Werte vom Sprachmodell blenden einen Artikel aus; Werte vom schnellen Klassifikator erscheinen als „KI ?“ und blenden nichts aus. Artikel, die noch nicht bewertet sind, werden gezeigt und nach Zeit sortiert.`,
        whyEverywhere: '„Warum?“ auf jeder Kachel zeigen',
        yourRules: 'Deine Regeln',
        rulesText:
            'Regeln, die du mit dem Agenten erstellst, greifen vor diesen Grenzen. Eine Regel, die Artikel immer zeigt, hat Vorrang.',
        seeRules: 'Deine Regeln ansehen',
        summaries: 'Zusammenfassungen',
        emailLanguage: 'Sprache der E-Mails',
        emailLanguageHint: 'Für den Digest und die anderen E-Mails, die wir dir schicken.',
        oneLine: 'Jeder Artikel bekommt eine Zeile in seiner Sprache: was passiert ist.',
        secondLine: 'Eine zweite Zeile ergänzen: warum es wichtig ist',
        comingSoon: 'Bald verfügbar',
        digest: 'Der Digest',
        presentation: 'Darstellung',
        backOnUpgrade: (title: string) =>
            `Dein Stream zeigt im kostenlosen Tarif Mosaik-Kacheln; ${title} kommt zurück, wenn du wieder upgradest. `,
        paidStyles: 'Gleichmäßiges Raster und kompakte Liste gibt es im bezahlten Tarif. ',
        upgrade: 'Upgrade',
        layout: 'Wie der Stream seine Artikel anordnet.',
        bounces: 'Deine E-Mails kommen zurück',
        tryAgain: 'Meine Adresse erneut versuchen',
        bouncesText: (email: string) =>
            `E-Mails an ${email} kommen als unzustellbar zurück, deshalb schicken wir nichts mehr dorthin, auch den Digest nicht. Links zum Zurücksetzen des Passworts und zur Bestätigung gehen weiterhin raus. Ändere unten deine Adresse oder sag uns Bescheid, sobald sie wieder E-Mails annimmt.`,
        yourProvider: 'deinem Anbieter',
        email: 'E-Mail:',
        neverShown: '. Wird anderen nie gezeigt.',
        sentTo: 'Wir haben einen Link an',
        changesWhen: ' geschickt; deine Adresse ändert sich, wenn du ihn öffnest.',
        newEmail: 'Neue E-Mail-Adresse',
        currentPassword: 'Aktuelles Passwort',
        passwordHint: 'Wir fragen danach, bevor sich deine E-Mail-Adresse ändert.',
        noPassword: (provider: string) =>
            `Dein Konto hat kein Passwort, melde dich also zuerst noch einmal mit ${provider} an.`,
        signInWith: (provider: string) => `Mit ${provider} anmelden`,
        changeEmail: 'E-Mail-Adresse ändern',
    },
};

const presentationValues: Presentation[] = ['mosaic', 'grid', 'list'];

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
    emailBounces,
}: Props) {
    const t = useTexts(texts);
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

    // Before a timezone is saved, the digest starts in this browser's. It is
    // a default, not an edit, so it doesn't count as an unsaved change.
    useEffect(() => {
        if (!form.data.digest.timezone) {
            const filled = { ...form.data.digest, timezone: browserTimezone() || 'UTC' };
            form.setData('digest', filled);
            form.setDefaults('digest', filled);
        }
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, []);

    function submit(event: FormEvent) {
        event.preventDefault();
        // An edit made while the save is on its way stays unsaved. The handle
        // is already lowercased, as the server stores it.
        const sent = form.data;
        form.put('/settings', { preserveScroll: true, onSuccess: () => form.setDefaults(sent) });
    }

    return (
        <UserShell title={t.title} area="settings">
            <form onSubmit={submit} className="app-stack app-pagehead-top">
                <PageHeader
                    title={t.title}
                    subtitle={t.subtitle}
                    actions={
                        <Button type="submit" variant="primary" disabled={form.processing || !form.isDirty}>
                            {t.save}
                        </Button>
                    }
                />
                <div className="app-columns">
                    <div className="app-stack">
                        <Card>
                            <CardHeading>{t.profile}</CardHeading>
                            <div className="app-stack">
                                <HandleField
                                    initial={settings.handle}
                                    error={form.errors.handle}
                                    hint={t.handleHint}
                                    onValueChange={(value) => form.setData('handle', value.toLowerCase())}
                                />
                                {emailBounces && <EmailBounceNotice email={email} />}
                                <EmailFields email={email} pendingEmail={pendingEmail} check={emailCheck} />
                                <div className="app-fields">
                                    <SelectField
                                        label={t.emailLanguage}
                                        aria-describedby="email-language-hint"
                                        options={languages}
                                        value={form.data.summaryLanguage}
                                        onChange={(event) => form.setData('summaryLanguage', event.target.value)}
                                    />
                                    <p id="email-language-hint" className="meta ng-muted">
                                        {t.emailLanguageHint}
                                    </p>
                                </div>
                            </div>
                        </Card>
                        <Card id="plan">
                            <CardHeading>{t.plan}</CardHeading>
                            <PlanBox plan={plan} billing={billing} agentCaps={agentCaps} checkout={checkout} />
                        </Card>
                        <Card id="recommendations">
                            <CardHeading>{t.recommendations}</CardHeading>
                            <div className="app-stack app-stack--tight">
                                {plan === 'paid' ? (
                                    <>
                                        <SegmentedControl
                                            label={t.whoSees}
                                            options={[
                                                { value: 'public', label: t.public },
                                                { value: 'private', label: t.private },
                                            ]}
                                            value={form.data.recommendPublic ? 'public' : 'private'}
                                            onChange={(value) => form.setData('recommendPublic', value === 'public')}
                                        />
                                        <p className="meta ng-muted">
                                            {t.defaultNote}{' '}
                                            <TextLink href={`/@${settings.handle}/recommends`}>
                                                @{settings.handle}/recommends
                                            </TextLink>
                                            .
                                        </p>
                                    </>
                                ) : (
                                    <p className="body ng-soft">
                                        {t.publicOn}{' '}
                                        <TextLink href={`/@${settings.handle}/recommends`}>
                                            @{settings.handle}/recommends
                                        </TextLink>
                                        {t.friendsSee}
                                    </p>
                                )}
                            </div>
                        </Card>
                        <Card id="blocked">
                            <CardHeading>{t.blocked}</CardHeading>
                            {blocked.length === 0 ? (
                                <p className="body ng-muted">{t.nobody}</p>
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
                                                {t.unblock}
                                            </Button>
                                        </li>
                                    ))}
                                </ul>
                            )}
                        </Card>
                    </div>
                    <div className="app-stack">
                        <Card>
                            <CardHeading>{t.ranking}</CardHeading>
                            <div className="app-stack">
                                <Slider
                                    label={t.factsBelow}
                                    value={form.data.factsMin}
                                    onChange={(value) => form.setData('factsMin', value)}
                                />
                                <Slider
                                    label={t.hypeAbove}
                                    value={form.data.hypeMax}
                                    onChange={(value) => form.setData('hypeMax', value)}
                                />
                                <Slider
                                    label={t.aiAbove}
                                    value={form.data.aiMax}
                                    onChange={(value) => form.setData('aiMax', value)}
                                />
                                {(form.errors.factsMin || form.errors.hypeMax || form.errors.aiMax) && (
                                    <p className="meta ng-muted">
                                        {form.errors.factsMin ?? form.errors.hypeMax ?? form.errors.aiMax}
                                    </p>
                                )}
                                <p className="meta ng-muted">
                                    {t.limits(form.data.factsMin, form.data.hypeMax, form.data.aiMax)}
                                </p>
                                <Checkbox
                                    label={t.whyEverywhere}
                                    checked={form.data.showWhyEverywhere}
                                    onChange={(event) => form.setData('showWhyEverywhere', event.target.checked)}
                                />
                            </div>
                        </Card>
                        <Card>
                            <CardHeading>{t.yourRules}</CardHeading>
                            <div className="app-stack app-stack--tight">
                                <p className="body ng-soft">{t.rulesText}</p>
                                <div>
                                    <Button href="/rules">{t.seeRules}</Button>
                                </div>
                            </div>
                        </Card>
                        <Card>
                            <CardHeading>{t.summaries}</CardHeading>
                            <div className="app-fields">
                                <p className="meta ng-muted">{t.oneLine}</p>
                                <Checkbox
                                    label={t.secondLine}
                                    description={t.comingSoon}
                                    checked={false}
                                    disabled
                                    readOnly
                                />
                            </div>
                        </Card>
                        {digest.entitled && (
                            <Card id="digest">
                                <CardHeading>{t.digest}</CardHeading>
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
                            <CardHeading>{t.presentation}</CardHeading>
                            <div className="app-stack app-stack--tight">
                                <div className="app-options">
                                    {presentationValues.map((value) => {
                                        const allowed =
                                            entitlements.presentations.includes(value) ||
                                            value === settings.presentation;
                                        return (
                                            <OptionCard
                                                key={value}
                                                name="presentation"
                                                title={t.styles[value].title}
                                                description={t.styles[value].description}
                                                selected={chosen === value}
                                                locked={!allowed}
                                                onSelect={() => form.setData('presentation', value)}
                                            />
                                        );
                                    })}
                                </div>
                                {form.errors.presentation && (
                                    <p className="app-error meta" role="alert">
                                        {form.errors.presentation}
                                    </p>
                                )}
                                {plan === 'free' ? (
                                    <p className="meta ng-muted">
                                        {presentation !== chosen
                                            ? t.backOnUpgrade(t.styles[chosen].title)
                                            : t.paidStyles}
                                        <a className="app-link app-underline" href="#plan">
                                            {t.upgrade}
                                        </a>
                                    </p>
                                ) : (
                                    <p className="meta ng-muted">{t.layout}</p>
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

/** The provider said mail to the address can't be delivered, so the app stopped sending to it. */
function EmailBounceNotice({ email }: { email: string }) {
    const t = useTexts(texts);
    const [sending, setSending] = useState(false);

    return (
        <NoticeBox
            status="warn"
            title={t.bounces}
            actions={
                <Button
                    type="button"
                    disabled={sending}
                    onClick={() =>
                        router.delete('/settings/email/bounce', {
                            preserveScroll: true,
                            onStart: () => setSending(true),
                            onFinish: () => setSending(false),
                        })
                    }
                >
                    {t.tryAgain}
                </Button>
            }
        >
            {t.bouncesText(email)}
        </NoticeBox>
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
    const t = useTexts(texts);
    const change = useForm({ email: '', current_password: '' });
    const provider = providerNames[check.provider ?? ''] ?? t.yourProvider;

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
                {t.email} <span className="body-strong">{email}</span>
                {t.neverShown}
                {pendingEmail && (
                    <>
                        {' '}
                        {t.sentTo} <span className="body-strong">{pendingEmail}</span>
                        {t.changesWhen}
                    </>
                )}
            </p>
            <TextInput
                label={t.newEmail}
                name="email"
                type="email"
                autoComplete="email"
                form={EMAIL_FORM}
                value={change.data.email}
                onChange={(event) => change.setData('email', event.target.value)}
                error={change.errors.email}
            />
            {check.password ? (
                <TextInput
                    label={t.currentPassword}
                    name="current_password"
                    type="password"
                    autoComplete="current-password"
                    form={EMAIL_FORM}
                    value={change.data.current_password}
                    onChange={(event) => change.setData('current_password', event.target.value)}
                    error={change.errors.current_password}
                    hint={t.passwordHint}
                />
            ) : (
                !check.confirmed && (
                    <p className="meta ng-muted">
                        {t.noPassword(provider)}{' '}
                        <a className="app-link" href="/settings/email/confirmation">
                            {t.signInWith(provider)}
                        </a>
                    </p>
                )
            )}
            <div>
                <Button
                    type="submit"
                    form={EMAIL_FORM}
                    disabled={
                        change.processing || change.data.email.trim() === '' || (!check.password && !check.confirmed)
                    }
                >
                    {t.changeEmail}
                </Button>
            </div>
        </div>
    );
}
