import { Button, Card, Logo } from '@ds';

import { GuestShell } from '../components/GuestShell';
import { CardHeading, Row } from '../components/Layout';

const points = [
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
];

export default function Welcome() {
    return (
        <GuestShell title="NewsGeister" wide>
            <div className="app-hero">
                <Logo wordmark={false} size={72} />
                <h1 className="display app-hero__title">The news you follow, without the noise.</h1>
                <p className="body ng-soft app-hero__text">
                    A calm stream of the stories from your own sources, ranked by what you like and checked for facts,
                    hype and AI.
                </p>
                <div className="app-buttons">
                    <Button variant="primary" href="/register">
                        Sign up
                    </Button>
                    <Button href="/login">Sign in</Button>
                </div>
            </div>
            <Row>
                {points.map((point) => (
                    <Card key={point.title}>
                        <CardHeading>{point.title}</CardHeading>
                        <p className="body ng-soft">{point.text}</p>
                    </Card>
                ))}
            </Row>
        </GuestShell>
    );
}
