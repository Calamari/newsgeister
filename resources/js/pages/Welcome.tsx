import { Button, Card, Logo } from '@ds';

import { GuestShell } from '../components/GuestShell';
import { CardHeading, Row } from '../components/Layout';
import { useTexts } from '../lib/i18n';

const texts = {
    en: {
        headline: 'The news you follow, without the noise.',
        intro: 'A calm stream of the stories from your own sources, ranked by what you like and checked for facts, hype and AI.',
        signUp: 'Sign up',
        signIn: 'Sign in',
        points: [
            {
                title: 'Your sources, one stream',
                text: 'Add the sites and feeds you trust. NewsGeister collects their stories and puts the best matches first.',
            },
            {
                title: 'Facts, hype and AI at a glance',
                text: 'Every story shows how factual it reads, how much it hypes and how likely it was written by AI. You set the limits.',
            },
            {
                title: 'Reading stays private',
                text: 'What you open, like or save shapes only your own stream. Other people see your handle, never your email.',
            },
        ],
    },
    de: {
        headline: 'Die Nachrichten, denen du folgst, ohne das Rauschen.',
        intro: 'Ein ruhiger Stream der Artikel aus deinen eigenen Quellen, sortiert nach dem, was dir gefällt, und geprüft auf Fakten, Hype und KI.',
        signUp: 'Registrieren',
        signIn: 'Anmelden',
        points: [
            {
                title: 'Deine Quellen, ein Stream',
                text: 'Füge die Seiten und Feeds hinzu, denen du vertraust. NewsGeister sammelt ihre Artikel und zeigt die besten zuerst.',
            },
            {
                title: 'Fakten, Hype und KI auf einen Blick',
                text: 'Jeder Artikel zeigt, wie faktenreich er ist, wie sehr er übertreibt und wie wahrscheinlich eine KI ihn geschrieben hat. Du legst die Grenzen fest.',
            },
            {
                title: 'Was du liest, bleibt privat',
                text: 'Was du öffnest, magst oder speicherst, prägt nur deinen eigenen Stream. Andere sehen deinen Handle, nie deine E-Mail-Adresse.',
            },
        ],
    },
};

export default function Welcome() {
    const t = useTexts(texts);

    return (
        <GuestShell title="NewsGeister" wide>
            <div className="app-hero">
                <Logo wordmark={false} size={72} />
                <h1 className="display app-hero__title">{t.headline}</h1>
                <p className="body ng-soft app-hero__text">{t.intro}</p>
                <div className="app-buttons">
                    <Button variant="primary" href="/register">
                        {t.signUp}
                    </Button>
                    <Button href="/login">{t.signIn}</Button>
                </div>
            </div>
            <Row>
                {t.points.map((point) => (
                    <Card key={point.title}>
                        <CardHeading>{point.title}</CardHeading>
                        <p className="body ng-soft">{point.text}</p>
                    </Card>
                ))}
            </Row>
        </GuestShell>
    );
}
