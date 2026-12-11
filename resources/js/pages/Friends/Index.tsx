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
import { request } from '../../lib/http';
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

function day(iso: string): string {
    return new Date(iso).toLocaleDateString('en-GB', { day: 'numeric', month: 'short' });
}

export default function Index(props: Props) {
    const { paid, friends, inbox, inboxPage, inboxMore, feed, feedPage, feedPages, feedMore, requests } = props;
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
    const subtitle = [
        friends.total === 1 ? '1 friend' : `${friends.total} friends`,
        unread > 0 ? `${unread} new for you` : null,
    ]
        .filter(Boolean)
        .join(' · ');

    return (
        <UserShell title="Friends" area="friends">
            <PageHeader
                title="Friends"
                subtitle={subtitle}
                actions={
                    <Button variant="primary" icon="plus" href="#invite">
                        Invite a friend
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
                                More friends
                            </Button>
                        </div>
                    )}
                </>
            ) : (
                <Card>
                    <CardHeading>No friends yet</CardHeading>
                    <p className="body ng-soft">
                        Find people by their handle, or invite someone by email or with a link. Friends see what you
                        recommend; they never see what you read, and they never change how your stream is ranked.
                    </p>
                </Card>
            )}
            <div className="app-columns">
                <div className="app-stack app-columns__main">
                    <h2 className="title-section">Recommended to you</h2>
                    {inbox.length === 0 ? (
                        <p className="body ng-muted">
                            When a friend recommends a story to you, it shows up here. Recommend one yourself from any
                            tile in your stream.
                        </p>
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
                                Show more
                            </Button>
                        </div>
                    )}

                    <h2 className="title-section">What your friends recommend</h2>
                    {paid ? (
                        feed.length === 0 ? (
                            <p className="body ng-muted">Nothing yet. Your friends' recommendations come here.</p>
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
                                <CardHeading>All your friends' recommendations in one place</CardHeading>
                                <Chip tone="lock">Paid</Chip>
                            </div>
                            <div className="app-stack app-stack--tight">
                                <p className="body ng-soft">
                                    The paid plan adds the combined feed of everything your friends recommend. On the
                                    free plan you can open each friend's page.
                                </p>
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
                                    <TextLink href="/settings#plan">See the plans</TextLink>
                                </p>
                            </div>
                        </Card>
                    )}
                    {paid && feedMore && (
                        <div className="app-more">
                            <Button onClick={() => more('feed', feedPage)} disabled={loading === 'feed'}>
                                Show more
                            </Button>
                        </div>
                    )}
                    {paid && !feedMore && feedPage >= feedPages && (
                        <p className="meta ng-muted">
                            That's all for now. Older recommendations are on each friend's page.
                        </p>
                    )}
                </div>
                <div className="app-stack">
                    <Card>
                        <CardHeading>Find a handle</CardHeading>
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
    if (requests.incoming.length === 0 && requests.sent.length === 0) {
        return null;
    }
    const answer = (handle: string, accept: boolean) =>
        router.put(`/friend-requests/${handle}`, { accept }, { preserveScroll: true });

    return (
        <Card>
            <CardHeading>Friend requests</CardHeading>
            <ul className="app-picks">
                {requests.incoming.map((p) => (
                    <li key={p.id} className="app-pick">
                        <HandleAvatar handle={p.handle} size="sm" />
                        <div className="app-lines">
                            <TextLink href={`/@${p.handle}/recommends`}>@{p.handle}</TextLink>
                            <span className="meta ng-muted">wants to be friends · {day(p.since)}</span>
                        </div>
                        <span className="app-buttons">
                            <Button size="sm" onClick={() => answer(p.handle, true)}>
                                Accept
                            </Button>
                            <Button size="sm" onClick={() => answer(p.handle, false)}>
                                Decline
                            </Button>
                        </span>
                    </li>
                ))}
                {requests.sent.map((p) => (
                    <li key={p.id} className="app-pick">
                        <HandleAvatar handle={p.handle} size="sm" />
                        <div className="app-lines">
                            <span className="body">@{p.handle}</span>
                            <span className="meta ng-muted">requested · {day(p.since)}</span>
                        </div>
                        <Button
                            size="sm"
                            onClick={() => router.delete(`/friend-requests/${p.handle}`, { preserveScroll: true })}
                        >
                            Take back
                        </Button>
                    </li>
                ))}
            </ul>
        </Card>
    );
}

function Invite({ inviteLinks, maxInviteLinks, savedStories, paid, handle }: Props & { handle: string }) {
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
            setError('Enter the address to invite.');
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
            <CardHeading>Invite a friend</CardHeading>
            <div className="app-stack app-stack--tight">
                <SelectField
                    label="With a story (optional)"
                    options={[
                        { value: '0', label: 'No story' },
                        ...savedStories.map((s) => ({ value: String(s.value), label: s.label })),
                    ]}
                    value={story}
                    onChange={(e) => setStory(e.target.value)}
                />
                <TextField
                    label="Email address"
                    type="text"
                    inputMode="email"
                    autoComplete="off"
                    value={emails}
                    onChange={(e) => setEmails(e.target.value)}
                    hint={error || 'One email with your handle and a link to join. Never shown to anyone.'}
                />
                {story !== '0' && (
                    <TextArea
                        label="Note (optional)"
                        value={note}
                        maxLength={500}
                        onChange={(e) => setNote(e.target.value)}
                    />
                )}
                {story !== '0' && !paid && (
                    <p className="meta ng-soft">Recommendations are public on your page, @{handle}/recommends.</p>
                )}
                {sent && <p className="meta">{sent}</p>}
                <div className="app-buttons">
                    <Button icon="send" onClick={send}>
                        Send
                    </Button>
                    <Button
                        onClick={() => router.post('/invite-links', {}, { preserveScroll: true })}
                        disabled={inviteLinks.length >= maxInviteLinks}
                    >
                        Copy a link
                    </Button>
                </div>
                {link && (
                    <div className="app-stack app-stack--tight">
                        <TextField
                            label="Your invite link"
                            readOnly
                            value={link}
                            onFocus={(e) => e.target.select()}
                            hint="Works once, for 30 days. It is shown only now."
                        />
                        <div>
                            <Button size="sm" onClick={copy}>
                                {copied ? 'Copied' : 'Copy'}
                            </Button>
                        </div>
                    </div>
                )}
                {inviteLinks.length > 0 && (
                    <ul className="app-picks">
                        {inviteLinks.map((l) => (
                            <li key={l.id} className="app-pick">
                                <div className="app-lines">
                                    <span className="body">Link made {day(l.createdAt)}</span>
                                    <span className="meta ng-muted">unused · works until {day(l.expiresAt)}</span>
                                </div>
                                <Button
                                    size="sm"
                                    onClick={() => router.delete(`/invite-links/${l.id}`, { preserveScroll: true })}
                                >
                                    Take back
                                </Button>
                            </li>
                        ))}
                    </ul>
                )}
            </div>
        </Card>
    );
}
