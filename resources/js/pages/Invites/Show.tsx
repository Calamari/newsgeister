import { Button, Card, PageHeader } from '@ds';
import { router } from '@inertiajs/react';

import { GuestShell } from '../../components/GuestShell';
import { LinkedText } from '../../components/LinkedText';
import { PublicStoryBody } from '../../components/RecommendationCard';
import { UserShell } from '../../components/UserShell';
import type { PublicStory } from '../../types/social';

interface Props {
    state: 'open' | 'used' | 'own';
    token: string;
    signedIn: boolean;
    inviter?: string;
    story?: PublicStory;
    note?: string;
    mayRegister?: boolean;
}

/** The page an invite link opens: who invites you, the story they sent, and joining or accepting. */
export default function Show({ state, token, signedIn, inviter, story, note, mayRegister }: Props) {
    let body;
    if (state === 'used') {
        body = (
            <Card>
                <p className="body">This invite has expired or was already used. Ask for a new one.</p>
            </Card>
        );
    } else if (state === 'own') {
        body = (
            <Card>
                <p className="body">This is your own invite link. Send it to the person you want to invite.</p>
            </Card>
        );
    } else {
        body = (
            <>
                {story && (
                    <Card padding="none" className="app-rec">
                        <PublicStoryBody item={story} />
                        {note && (
                            <div className="app-rec__talk">
                                <p className="body">
                                    <span className="body-strong">@{inviter}</span> · <LinkedText text={note} />
                                </p>
                            </div>
                        )}
                    </Card>
                )}
                <Card>
                    <div className="app-stack app-stack--tight">
                        {signedIn ? (
                            <>
                                <p className="body">Accept, and you and @{inviter} are friends on NewsGeister.</p>
                                <div>
                                    <Button
                                        variant="primary"
                                        onClick={() => router.post(`/invites/${token}/acceptance`)}
                                    >
                                        Accept
                                    </Button>
                                </div>
                            </>
                        ) : (
                            <>
                                <p className="body">
                                    NewsGeister is a calm news reader that ranks stories by facts, not hype. Join, and
                                    you and @{inviter} are friends right away.
                                </p>
                                <div className="app-buttons">
                                    {mayRegister && (
                                        <Button variant="primary" href="/register">
                                            Sign up
                                        </Button>
                                    )}
                                    <Button href="/login">I have an account</Button>
                                </div>
                            </>
                        )}
                    </div>
                </Card>
            </>
        );
    }

    const header = <PageHeader title={state === 'open' ? `@${inviter} invites you` : 'Invite'} />;

    if (signedIn) {
        return (
            <UserShell title="Invite" area="friends">
                {header}
                {body}
            </UserShell>
        );
    }

    return (
        <GuestShell title="Invite">
            <div className="app-stack">
                {header}
                {body}
            </div>
        </GuestShell>
    );
}
