import { Button, Card, Chip, PageHeader, SelectField, TextField } from '@ds';
import { router, usePage } from '@inertiajs/react';
import { useState } from 'react';

import { UpgradeChoice } from '../../components/Billing';
import { FriendTile } from '../../components/FriendTile';
import { HandleAvatar } from '../../components/HandleAvatar';
import { HandleSearch } from '../../components/HandleSearch';
import { CardHeading } from '../../components/Layout';
import { RecommendationCard } from '../../components/RecommendationCard';
import { RecommendDialog, splitEmails } from '../../components/RecommendDialog';
import { ReportDialog } from '../../components/ReportDialog';
import { TextArea } from '../../components/TextArea';
import { TextLink } from '../../components/TextLink';
import { UserShell } from '../../components/UserShell';
import { useFormat } from '../../lib/format';
import { request } from '../../lib/http';
import { useTexts } from '../../lib/i18n';
import type { BillingView } from '../../types/billing';
import type { Friend, InviteLink, Person, RecommendationCard as Rec } from '../../types/social';

interface Props {
    paid: boolean;
    /** For the teaser's Upgrade button; null on the paid plan. */
    billing: BillingView | null;
    friends: { list: Friend[]; total: number; page: number; more: boolean };
    inbox: Rec[];
    inboxPage: number;
    inboxMore: boolean;
    feed: Rec[];
    feedPage: number;
    /** The feed stops after this many pages. */
    feedPages: number;
    feedMore: boolean;
    requests: { incoming: Person[]; sent: Person[] };
    inviteLinks: InviteLink[];
    maxInviteLinks: number;
    savedStories: Array<{ value: number; label: string }>;
}

const texts = {
    en: {
        friends: (n: number) => (n === 1 ? '1 friend' : `${n} friends`),
        newForYou: (n: number) => `${n} new for you`,
        title: 'Friends',
        invite: 'Invite a friend',
        moreFriends: 'More friends',
        none: 'No friends yet',
        noneText:
            'Find people by their handle, or invite someone by email or with a link. Friends see what you recommend; they never see what you read, and they never change how your stream is ranked.',
        toYou: 'Recommended to you',
        toYouNone:
            'When a friend recommends a story to you, it shows up here. Recommend one yourself from any tile in your stream.',
        more: 'Show more',
        theirs: 'What your friends recommend',
        theirsNone: 'Nothing yet. Your friends’ recommendations come here.',
        allInOne: 'All your friends’ recommendations in one place',
        paid: 'Paid',
        paidText:
            'The paid plan adds the combined feed of everything your friends recommend. On the free plan you can open each friend’s page.',
        plans: 'See the plans',
        allForNow: 'That’s all for now. Older recommendations are on each friend’s page.',
        find: 'Find a handle',
        requests: 'Friend requests',
        wants: (day: string) => `wants to be friends · ${day}`,
        accept: 'Accept',
        decline: 'Decline',
        requested: (day: string) => `requested · ${day}`,
        takeBack: 'Take back',
        enterAddress: 'Enter the address to invite.',
        withStory: 'With a story (optional)',
        noStory: 'No story',
        email: 'Email address',
        emailHint: 'One email with your handle and a link to join. Never shown to anyone.',
        note: 'Note (optional)',
        publicOnPage: (handle: string) => `Recommendations are public on your page, @${handle}/recommends.`,
        send: 'Send',
        copyLink: 'Copy a link',
        yourLink: 'Your invite link',
        linkHint: 'Works once, for 30 days. It is shown only now.',
        copied: 'Copied',
        copy: 'Copy',
        linkMade: (day: string) => `Link made ${day}`,
        unused: (day: string) => `unused · works until ${day}`,
    },
    de: {
        friends: (n: number) => (n === 1 ? '1 Freund' : `${n} Freunde`),
        newForYou: (n: number) => `${n} neu für dich`,
        title: 'Freunde',
        invite: 'Freund einladen',
        moreFriends: 'Weitere Freunde',
        none: 'Noch keine Freunde',
        noneText:
            'Finde Menschen über ihren Handle oder lade jemanden per E-Mail oder mit einem Link ein. Freunde sehen, was du empfiehlst; sie sehen nie, was du liest, und sie ändern nie, wie dein Stream sortiert wird.',
        toYou: 'Dir empfohlen',
        toYouNone:
            'Wenn dir ein Freund einen Artikel empfiehlt, erscheint er hier. Empfiehl selbst einen von jeder Kachel in deinem Stream.',
        more: 'Mehr anzeigen',
        theirs: 'Was deine Freunde empfehlen',
        theirsNone: 'Noch nichts. Die Empfehlungen deiner Freunde erscheinen hier.',
        allInOne: 'Alle Empfehlungen deiner Freunde an einem Ort',
        paid: 'Paid',
        paidText:
            'Der bezahlte Tarif bietet den gemeinsamen Feed von allem, was deine Freunde empfehlen. Im kostenlosen Tarif kannst du die Seite jedes Freundes öffnen.',
        plans: 'Tarife ansehen',
        allForNow: 'Das ist erst mal alles. Ältere Empfehlungen stehen auf der Seite jedes Freundes.',
        find: 'Handle suchen',
        requests: 'Freundschaftsanfragen',
        wants: (day: string) => `möchte befreundet sein · ${day}`,
        accept: 'Annehmen',
        decline: 'Ablehnen',
        requested: (day: string) => `angefragt · ${day}`,
        takeBack: 'Zurücknehmen',
        enterAddress: 'Gib die Adresse ein, die du einladen möchtest.',
        withStory: 'Mit einem Artikel (freiwillig)',
        noStory: 'Kein Artikel',
        email: 'E-Mail-Adresse',
        emailHint: 'Eine E-Mail mit deinem Handle und einem Link zum Mitmachen. Die Adresse sieht niemand.',
        note: 'Notiz (freiwillig)',
        publicOnPage: (handle: string) => `Empfehlungen sind öffentlich auf deiner Seite @${handle}/recommends.`,
        send: 'Senden',
        copyLink: 'Link kopieren',
        yourLink: 'Dein Einladungslink',
        linkHint: 'Funktioniert einmal, 30 Tage lang. Er wird nur jetzt angezeigt.',
        copied: 'Kopiert',
        copy: 'Kopieren',
        linkMade: (day: string) => `Link vom ${day}`,
        unused: (day: string) => `unbenutzt · gilt bis ${day}`,
    },
};

/** "3 Dec": the short day of requests and links. */
function useDay() {
    const format = useFormat();

    return (iso: string) => format.date(iso, { day: 'numeric', month: 'short' });
}

export default function Index(props: Props) {
    const { paid, friends, inbox, inboxPage, inboxMore, feed, feedPage, feedPages, feedMore, requests } = props;
    const t = useTexts(texts);
    const handle = usePage().props.auth.user?.handle ?? '';
    const [reporting, setReporting] = useState<{ recommendationId: number; commentId?: number } | null>(null);
    const [recommending, setRecommending] = useState<number | null>(null);
    const [loading, setLoading] = useState('');

    const more = (key: 'inbox' | 'feed' | 'friends', page: number) =>
        router.reload({
            data: { [key]: page + 1 },
            only: key === 'friends' ? ['friends'] : [key, `${key}Page`, `${key}More`],
            preserveUrl: true,
            onStart: () => setLoading(key),
            onFinish: () => setLoading(''),
        });

    const unread = inbox.filter((r) => r.unread).length;
    const subtitle = [t.friends(friends.total), unread > 0 ? t.newForYou(unread) : null].filter(Boolean).join(' · ');

    return (
        <UserShell title={t.title} area="friends">
            <PageHeader
                title={t.title}
                subtitle={subtitle}
                actions={
                    <Button variant="primary" icon="plus" href="#invite">
                        {t.invite}
                    </Button>
                }
            />
            {friends.list.length > 0 ? (
                <>
                    <div className="app-row">
                        {friends.list.map((f) => (
                            <FriendTile key={f.id} friend={f} />
                        ))}
                    </div>
                    {friends.more && (
                        <div className="app-more">
                            <Button onClick={() => more('friends', friends.page)} disabled={loading === 'friends'}>
                                {t.moreFriends}
                            </Button>
                        </div>
                    )}
                </>
            ) : (
                <Card>
                    <CardHeading>{t.none}</CardHeading>
                    <p className="body ng-soft">{t.noneText}</p>
                </Card>
            )}
            <div className="app-columns">
                <div className="app-stack app-columns__main">
                    <h2 className="title-section">{t.toYou}</h2>
                    {inbox.length === 0 ? (
                        <p className="body ng-muted">{t.toYouNone}</p>
                    ) : (
                        inbox.map((rec) => (
                            <RecommendationCard
                                key={rec.id}
                                rec={rec}
                                context="inbox"
                                onReport={setReporting}
                                onRecommend={setRecommending}
                            />
                        ))
                    )}
                    {inboxMore && (
                        <div className="app-more">
                            <Button onClick={() => more('inbox', inboxPage)} disabled={loading === 'inbox'}>
                                {t.more}
                            </Button>
                        </div>
                    )}

                    <h2 className="title-section">{t.theirs}</h2>
                    {paid ? (
                        feed.length === 0 ? (
                            <p className="body ng-muted">{t.theirsNone}</p>
                        ) : (
                            feed.map((rec) => (
                                <RecommendationCard
                                    key={rec.id}
                                    rec={rec}
                                    context="feed"
                                    onReport={setReporting}
                                    onRecommend={setRecommending}
                                />
                            ))
                        )
                    ) : (
                        <Card className="app-dashed">
                            <div className="app-cardtop">
                                <CardHeading>{t.allInOne}</CardHeading>
                                <Chip tone="lock">{t.paid}</Chip>
                            </div>
                            <div className="app-stack app-stack--tight">
                                <p className="body ng-soft">{t.paidText}</p>
                                {props.billing && (props.billing.canUpgrade || !props.billing.enabled) && (
                                    <UpgradeChoice
                                        enabled={props.billing.enabled}
                                        prices={props.billing.prices}
                                        smallBusiness={props.billing.smallBusiness}
                                        choose={false}
                                        primary={false}
                                    />
                                )}
                                <p className="meta">
                                    <TextLink href="/settings#plan">{t.plans}</TextLink>
                                </p>
                            </div>
                        </Card>
                    )}
                    {paid && feedMore && (
                        <div className="app-more">
                            <Button onClick={() => more('feed', feedPage)} disabled={loading === 'feed'}>
                                {t.more}
                            </Button>
                        </div>
                    )}
                    {paid && !feedMore && feedPage >= feedPages && <p className="meta ng-muted">{t.allForNow}</p>}
                </div>
                <div className="app-stack">
                    <Card>
                        <CardHeading>{t.find}</CardHeading>
                        <HandleSearch />
                    </Card>
                    <Requests requests={requests} />
                    <Invite {...props} handle={handle} />
                </div>
            </div>
            <ReportDialog target={reporting} onClose={() => setReporting(null)} />
            <RecommendDialog itemId={recommending} onClose={() => setRecommending(null)} />
        </UserShell>
    );
}

function Requests({ requests }: { requests: Props['requests'] }) {
    const t = useTexts(texts);
    const day = useDay();
    if (requests.incoming.length === 0 && requests.sent.length === 0) {
        return null;
    }
    const answer = (handle: string, accept: boolean) =>
        router.put(`/friend-requests/${handle}`, { accept }, { preserveScroll: true });

    return (
        <Card>
            <CardHeading>{t.requests}</CardHeading>
            <ul className="app-picks">
                {requests.incoming.map((p) => (
                    <li key={p.id} className="app-pick">
                        <HandleAvatar handle={p.handle} size="sm" />
                        <div className="app-lines">
                            <TextLink href={`/@${p.handle}/recommends`}>@{p.handle}</TextLink>
                            <span className="meta ng-muted">{t.wants(day(p.since))}</span>
                        </div>
                        <span className="app-buttons">
                            <Button size="sm" onClick={() => answer(p.handle, true)}>
                                {t.accept}
                            </Button>
                            <Button size="sm" onClick={() => answer(p.handle, false)}>
                                {t.decline}
                            </Button>
                        </span>
                    </li>
                ))}
                {requests.sent.map((p) => (
                    <li key={p.id} className="app-pick">
                        <HandleAvatar handle={p.handle} size="sm" />
                        <div className="app-lines">
                            <span className="body">@{p.handle}</span>
                            <span className="meta ng-muted">{t.requested(day(p.since))}</span>
                        </div>
                        <Button
                            size="sm"
                            onClick={() => router.delete(`/friend-requests/${p.handle}`, { preserveScroll: true })}
                        >
                            {t.takeBack}
                        </Button>
                    </li>
                ))}
            </ul>
        </Card>
    );
}

function Invite({ inviteLinks, maxInviteLinks, savedStories, paid, handle }: Props & { handle: string }) {
    const t = useTexts(texts);
    const day = useDay();
    const { flash } = usePage();
    const [story, setStory] = useState('0');
    const [emails, setEmails] = useState('');
    const [note, setNote] = useState('');
    const [error, setError] = useState('');
    const [sent, setSent] = useState('');
    const [copied, setCopied] = useState(false);
    const link = typeof flash.inviteLink === 'string' ? flash.inviteLink : '';

    const send = async () => {
        if (splitEmails(emails).length === 0) {
            setError(t.enterAddress);
            return;
        }
        const answer = await request<{ message: string }>('POST', '/recommendations', {
            itemId: Number(story),
            emails: splitEmails(emails),
            note,
            public: true,
        });
        if (answer.ok && answer.data) {
            setSent(answer.data.message);
            setEmails('');
            setNote('');
            setError('');
        } else {
            setSent('');
            setError(Object.values(answer.errors)[0]?.[0] ?? answer.message);
        }
    };
    const copy = async () => {
        await navigator.clipboard?.writeText(link);
        setCopied(true);
    };

    return (
        <Card id="invite">
            <CardHeading>{t.invite}</CardHeading>
            <div className="app-stack app-stack--tight">
                <SelectField
                    label={t.withStory}
                    options={[
                        { value: '0', label: t.noStory },
                        ...savedStories.map((s) => ({ value: String(s.value), label: s.label })),
                    ]}
                    value={story}
                    onChange={(e) => setStory(e.target.value)}
                />
                <TextField
                    label={t.email}
                    type="text"
                    inputMode="email"
                    autoComplete="off"
                    value={emails}
                    onChange={(e) => setEmails(e.target.value)}
                    hint={error || t.emailHint}
                />
                {story !== '0' && (
                    <TextArea label={t.note} value={note} maxLength={500} onChange={(e) => setNote(e.target.value)} />
                )}
                {story !== '0' && !paid && <p className="meta ng-soft">{t.publicOnPage(handle)}</p>}
                {sent && <p className="meta">{sent}</p>}
                <div className="app-buttons">
                    <Button icon="send" onClick={send}>
                        {t.send}
                    </Button>
                    <Button
                        onClick={() => router.post('/invite-links', {}, { preserveScroll: true })}
                        disabled={inviteLinks.length >= maxInviteLinks}
                    >
                        {t.copyLink}
                    </Button>
                </div>
                {link && (
                    <div className="app-stack app-stack--tight">
                        <TextField
                            label={t.yourLink}
                            readOnly
                            value={link}
                            onFocus={(e) => e.target.select()}
                            hint={t.linkHint}
                        />
                        <div>
                            <Button size="sm" onClick={copy}>
                                {copied ? t.copied : t.copy}
                            </Button>
                        </div>
                    </div>
                )}
                {inviteLinks.length > 0 && (
                    <ul className="app-picks">
                        {inviteLinks.map((l) => (
                            <li key={l.id} className="app-pick">
                                <div className="app-lines">
                                    <span className="body">{t.linkMade(day(l.createdAt))}</span>
                                    <span className="meta ng-muted">{t.unused(day(l.expiresAt))}</span>
                                </div>
                                <Button
                                    size="sm"
                                    onClick={() => router.delete(`/invite-links/${l.id}`, { preserveScroll: true })}
                                >
                                    {t.takeBack}
                                </Button>
                            </li>
                        ))}
                    </ul>
                )}
            </div>
        </Card>
    );
}
