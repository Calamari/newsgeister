import { Button, Card, Checkbox, PageHeader, StatusBadge } from '@ds';
import { Form, router } from '@inertiajs/react';

import { AdminShell } from '../../../components/AdminShell';
import { ArticleText } from '../../../components/ArticleText';
import { FactList } from '../../../components/FactList';
import { CardHeading, Row } from '../../../components/Layout';
import { RubricFields } from '../../../components/RubricFields';
import { SignalsTable } from '../../../components/SignalsTable';
import { StorySignals } from '../../../components/StorySignals';
import { TextLink } from '../../../components/TextLink';
import { useTexts } from '../../../lib/i18n';
import type { CurationItem, RubricForm, ScoreView, Signals } from '../../../types/eval';

const texts = {
    en: {
        back: 'Back to the candidates',
        source: 'Source',
        link: 'Link',
        open: 'Open the article',
        language: 'Language',
        textFrom: 'Text from',
        feed: 'The feed entry',
        page: 'The article page',
        entries: 'Entries for it',
        noneYet: 'None yet',
        article: 'Article',
        scorers: 'Scorers',
        blind: 'Blind mode: the scorers’ values stay hidden until you save your own, so they don’t steer you.',
        show: 'Show the scorers’ values now',
        review: 'A scorer routed this article to review',
        yourEntry: (id: number) => `Your entry #${id}`,
        shadow: ' (shadow)',
        notScored: (version: string) => `No scorer has scored this article for rubric ${version} yet.`,
        yours: 'Your values',
        savedAs: (id: number) => `Saved as entry #${id}. Your values are next to the scorers’ above.`,
        edit: 'Edit the entry',
        save: 'Save to the eval set',
    },
    de: {
        back: 'Zurück zu den Kandidaten',
        source: 'Quelle',
        link: 'Link',
        open: 'Artikel öffnen',
        language: 'Sprache',
        textFrom: 'Text aus',
        feed: 'dem Feed-Eintrag',
        page: 'der Artikelseite',
        entries: 'Einträge dazu',
        noneYet: 'Noch keine',
        article: 'Artikel',
        scorers: 'Scorer',
        blind: 'Blindmodus: Die Werte der Scorer bleiben verborgen, bis du deine eigenen speicherst, damit sie dich nicht lenken.',
        show: 'Die Werte der Scorer jetzt zeigen',
        review: 'Ein Scorer hat diesen Artikel zur Prüfung geschickt',
        yourEntry: (id: number) => `Dein Eintrag #${id}`,
        shadow: ' (Schatten)',
        notScored: (version: string) => `Noch kein Scorer hat diesen Artikel für Rubrik ${version} bewertet.`,
        yours: 'Deine Werte',
        savedAs: (id: number) => `Als Eintrag #${id} gespeichert. Deine Werte stehen oben neben denen der Scorer.`,
        edit: 'Eintrag bearbeiten',
        save: 'Ins Eval-Set speichern',
    },
};

interface Props {
    item: CurationItem;
    origin: string;
    blind: boolean;
    saved: number;
    savedSignals: Signals | null;
    activeScorer: string;
    shadowScorer: string;
    rubricVersion: string;
    form: RubricForm;
}

function bars(score: ScoreView) {
    const facts = Math.round(((score.facts_density ?? 1) + (score.facts_sourcing ?? 1)) / 2);

    return <StorySignals signals={{ facts, hype: score.hype ?? 1, ai: score.ai_likelihood ?? 1, aiUnsure: false }} />;
}

export default function Item({
    item,
    origin,
    blind,
    saved,
    savedSignals,
    activeScorer,
    shadowScorer,
    rubricVersion,
    form,
}: Props) {
    const t = useTexts(texts);
    const title = item.title || item.url;
    const active = item.scores?.find((s) => s.scorer === activeScorer);
    const visit = (options: Record<string, string | number>) =>
        router.get(`/admin/eval/items/${item.id}`, { origin, ...options }, { preserveScroll: true });

    return (
        <AdminShell title={title}>
            <PageHeader
                title={title}
                subtitle={
                    <TextLink href={`/admin/eval?list=${origin === 'manual' ? 'search' : origin}`}>{t.back}</TextLink>
                }
            />
            <Card>
                <FactList
                    facts={[
                        { label: t.source, value: item.sourceTitle },
                        {
                            label: t.link,
                            value: (
                                <TextLink href={item.url} external>
                                    {t.open}
                                </TextLink>
                            ),
                        },
                        { label: t.language, value: item.language || '–' },
                        { label: t.textFrom, value: item.contentOrigin === 'feed' ? t.feed : t.page },
                        {
                            label: t.entries,
                            value: item.entryIds.length ? item.entryIds.map((id) => `#${id}`).join(', ') : t.noneYet,
                        },
                    ]}
                />
            </Card>
            <Row>
                <Card>
                    <CardHeading>{t.article}</CardHeading>
                    <ArticleText text={item.text} />
                </Card>
                <div className="app-stack">
                    <Card>
                        <CardHeading>{t.scorers}</CardHeading>
                        {blind ? (
                            <div className="app-stack">
                                <p className="body ng-muted">{t.blind}</p>
                                <Checkbox label={t.show} checked={false} onChange={() => visit({ blind: '0' })} />
                            </div>
                        ) : item.scores && item.scores.length > 0 ? (
                            <div className="app-stack">
                                {active && bars(active)}
                                {item.scores.some((s) => s.route === 'review') && (
                                    <StatusBadge status="warn">{t.review}</StatusBadge>
                                )}
                                <SignalsTable
                                    columns={[
                                        ...(savedSignals ? [{ label: t.yourEntry(saved), signals: savedSignals }] : []),
                                        ...item.scores.map((s) => ({
                                            label: `${s.scorer}${s.scorer === shadowScorer ? t.shadow : ''}`,
                                            signals: s,
                                            confidences: s.confidences,
                                        })),
                                    ]}
                                />
                            </div>
                        ) : (
                            <p className="body ng-muted">{t.notScored(rubricVersion)}</p>
                        )}
                    </Card>
                    <Card>
                        <CardHeading>{t.yours}</CardHeading>
                        {saved > 0 ? (
                            <div className="app-stack">
                                <p className="body">{t.savedAs(saved)}</p>
                                <Button href={`/admin/eval/entries/${saved}/edit`}>{t.edit}</Button>
                            </div>
                        ) : (
                            <Form action="/admin/eval/entries" method="post">
                                {({ errors, processing }) => (
                                    <div className="app-stack">
                                        <input type="hidden" name="item_id" value={item.id} />
                                        <input type="hidden" name="origin" value={origin} />
                                        <RubricFields rubric={form} errors={errors} />
                                        <div>
                                            <Button type="submit" variant="primary" disabled={processing}>
                                                {t.save}
                                            </Button>
                                        </div>
                                    </div>
                                )}
                            </Form>
                        )}
                    </Card>
                </div>
            </Row>
        </AdminShell>
    );
}
