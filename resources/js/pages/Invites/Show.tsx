import { Button, Card, PageHeader } from '@ds';
import { router } from '@inertiajs/react';

import { GuestShell } from '../../components/GuestShell';
import { LinkedText } from '../../components/LinkedText';
import { PublicStoryBody } from '../../components/RecommendationCard';
import { UserShell } from '../../components/UserShell';
import { useTexts } from '../../lib/i18n';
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

const texts = {
    en: {
        title: 'Invite',
        used: 'This invite has expired or was already used. Ask for a new one.',
        own: 'This is your own invite link. Send it to the person you want to invite.',
        invites: (inviter: string) => `@${inviter} invites you`,
        join: (inviter: string) =>
            `NewsGeister is a calm news reader that ranks stories by facts, not hype. Join, and you and @${inviter} are friends right away.`,
        signUp: 'Sign up',
        haveAccount: 'I have an account',
        acceptText: (inviter: string) => `Accept, and you and @${inviter} are friends on NewsGeister.`,
        accept: 'Accept',
    },
    de: {
        title: 'Einladung',
        used: 'Diese Einladung ist abgelaufen oder wurde schon benutzt. Bitte um eine neue.',
        own: 'Das ist dein eigener Einladungslink. Schick ihn der Person, die du einladen möchtest.',
        invites: (inviter: string) => `@${inviter} lädt dich ein`,
        join: (inviter: string) =>
            `NewsGeister ist ein ruhiger Nachrichtenleser, der Artikel nach Fakten statt nach Hype sortiert. Melde dich an, und du und @${inviter} seid sofort Freunde.`,
        signUp: 'Registrieren',
        haveAccount: 'Ich habe ein Konto',
        acceptText: (inviter: string) => `Nimm an, und du und @${inviter} seid Freunde auf NewsGeister.`,
        accept: 'Annehmen',
    },
};

/** The page an invite link opens: who invites you, the story they sent, and joining or accepting. Guests read it in their language. */
export default function Show({ state, token, signedIn, inviter, story, note, mayRegister }: Props) {
    const guest = useTexts(texts);
    const t = signedIn ? texts.en : guest;
    let body;
    if (state === 'used') {
        body = (
            <Card>
                <p className="body">{t.used}</p>
            </Card>
        );
    } else if (state === 'own') {
        body = (
            <Card>
                <p className="body">{t.own}</p>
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
                                <p className="body">{t.acceptText(inviter ?? '')}</p>
                                <div>
                                    <Button
                                        variant="primary"
                                        onClick={() => router.post(`/invites/${token}/acceptance`)}
                                    >
                                        {t.accept}
                                    </Button>
                                </div>
                            </>
                        ) : (
                            <>
                                <p className="body">{t.join(inviter ?? '')}</p>
                                <div className="app-buttons">
                                    {mayRegister && (
                                        <Button variant="primary" href="/register">
                                            {t.signUp}
                                        </Button>
                                    )}
                                    <Button href="/login">{t.haveAccount}</Button>
                                </div>
                            </>
                        )}
                    </div>
                </Card>
            </>
        );
    }

    const header = <PageHeader title={state === 'open' ? t.invites(inviter ?? '') : t.title} />;

    if (signedIn) {
        return (
            <UserShell title={t.title} area="friends">
                {header}
                {body}
            </UserShell>
        );
    }

    return (
        <GuestShell title={t.title}>
            <div className="app-stack">
                {header}
                {body}
            </div>
        </GuestShell>
    );
}
