import { Button, Card } from '@ds';

import { useTexts } from '../lib/i18n';
import { EmptyStand } from './EmptyState';
import { CardHeading, Row } from './Layout';

const texts = {
    en: {
        title: 'Welcome to NewsGeister',
        text: 'Your stream fills with the sources you pick. Is there a blog or news site you would like to read, or would you rather see what other readers here already follow?',
        ownTitle: 'I know what I want to read',
        ownText:
            'Paste the address of a blog or news site. We find its feed and show you its latest stories before you add it.',
        own: 'Add a source',
        othersTitle: 'Show me what others read',
        othersText:
            'Browse the catalogue of sources other readers here follow. The most read come first, and you add the ones you like with one click.',
        popular: (names: string) => `Popular here: ${names}`,
        others: 'Browse the catalogue',
    },
    de: {
        title: 'Willkommen bei NewsGeister',
        text: 'Dein Stream füllt sich mit den Quellen, die du auswählst. Gibt es einen Blog oder eine Nachrichtenseite, die du lesen möchtest, oder schaust du lieber, was andere hier schon lesen?',
        ownTitle: 'Ich weiß, was ich lesen will',
        ownText:
            'Füge die Adresse eines Blogs oder einer Nachrichtenseite ein. Wir suchen den Feed und zeigen dir die neuesten Artikel, bevor du die Quelle hinzufügst.',
        own: 'Quelle hinzufügen',
        othersTitle: 'Zeig mir, was andere lesen',
        othersText:
            'Stöbere im Katalog der Quellen, denen andere hier folgen. Die beliebtesten stehen oben, und was dir gefällt, fügst du mit einem Klick hinzu.',
        popular: (names: string) => `Beliebt hier: ${names}`,
        others: 'Katalog durchsuchen',
    },
};

/**
 * What the stream shows a person who follows no source yet: the empty news
 * stand with its ghost, a greeting, and the two ways to start, side by side.
 * The catalogue is the easier start, so it has the primary button. `popular`
 * names a few catalogue sources to make that choice concrete; empty while
 * the catalogue has too few readers to suggest any.
 */
export function Welcome({ popular }: { popular: string[] }) {
    const t = useTexts(texts);

    return (
        <section className="app-welcome" aria-labelledby="welcome-title">
            <div className="app-emptystate">
                <EmptyStand />
                <h1 id="welcome-title" className="title-page app-emptystate__title">
                    {t.title}
                </h1>
                <p className="body ng-soft app-emptystate__text">{t.text}</p>
            </div>
            <Row>
                <Card>
                    <div className="app-welcome__choice">
                        <CardHeading>{t.ownTitle}</CardHeading>
                        <p className="body ng-soft">{t.ownText}</p>
                        <div className="app-welcome__action">
                            <Button icon="plus" href="/sources/add">
                                {t.own}
                            </Button>
                        </div>
                    </div>
                </Card>
                <Card>
                    <div className="app-welcome__choice">
                        <CardHeading>{t.othersTitle}</CardHeading>
                        <p className="body ng-soft">{t.othersText}</p>
                        {popular.length > 0 && <p className="meta ng-muted">{t.popular(popular.join(', '))}</p>}
                        <div className="app-welcome__action">
                            <Button variant="primary" icon="search" href="/sources/catalogue">
                                {t.others}
                            </Button>
                        </div>
                    </div>
                </Card>
            </Row>
        </section>
    );
}
