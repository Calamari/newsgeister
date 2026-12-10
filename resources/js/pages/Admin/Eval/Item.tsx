import { Button, Card, Checkbox, PageHeader, SignalBars, StatusBadge } from '@ds';
import { Form, router } from '@inertiajs/react';

import { AdminShell } from '../../../components/AdminShell';
import { ArticleText } from '../../../components/ArticleText';
import { FactList } from '../../../components/FactList';
import { CardHeading, Row } from '../../../components/Layout';
import { RubricFields } from '../../../components/RubricFields';
import { SignalsTable } from '../../../components/SignalsTable';
import { TextLink } from '../../../components/TextLink';
import type { CurationItem, RubricForm, ScoreView, Signals } from '../../../types/eval';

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

    return <SignalBars facts={facts} hype={score.hype ?? 1} ai={score.ai_likelihood ?? 1} />;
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
    const title = item.title || item.url;
    const active = item.scores?.find((s) => s.scorer === activeScorer);
    const visit = (options: Record<string, string | number>) =>
        router.get(`/admin/eval/items/${item.id}`, { origin, ...options }, { preserveScroll: true });

    return (
        <AdminShell title={title}>
            <PageHeader
                title={title}
                subtitle={
                    <TextLink href={`/admin/eval?list=${origin === 'manual' ? 'search' : origin}`}>
                        Back to the candidates
                    </TextLink>
                }
            />
            <Card>
                <FactList
                    facts={[
                        { label: 'Source', value: item.sourceTitle },
                        {
                            label: 'Link',
                            value: (
                                <TextLink href={item.url} external>
                                    Open the article
                                </TextLink>
                            ),
                        },
                        { label: 'Language', value: item.language || '–' },
                        {
                            label: 'Text from',
                            value: item.contentOrigin === 'feed' ? 'The feed entry' : 'The article page',
                        },
                        {
                            label: 'Entries for it',
                            value: item.entryIds.length ? item.entryIds.map((id) => `#${id}`).join(', ') : 'None yet',
                        },
                    ]}
                />
            </Card>
            <Row>
                <Card>
                    <CardHeading>Article</CardHeading>
                    <ArticleText text={item.text} />
                </Card>
                <div className="app-stack">
                    <Card>
                        <CardHeading>Scorers</CardHeading>
                        {blind ? (
                            <div className="app-stack">
                                <p className="body ng-muted">
                                    Blind mode: the scorers' values stay hidden until you save your own, so they don't
                                    steer you.
                                </p>
                                <Checkbox
                                    label="Show the scorers' values now"
                                    checked={false}
                                    onChange={() => visit({ blind: '0' })}
                                />
                            </div>
                        ) : item.scores && item.scores.length > 0 ? (
                            <div className="app-stack">
                                {active && bars(active)}
                                {item.scores.some((s) => s.route === 'review') && (
                                    <StatusBadge status="warn">A scorer routed this article to review</StatusBadge>
                                )}
                                <SignalsTable
                                    columns={[
                                        ...(savedSignals
                                            ? [{ label: `Your entry #${saved}`, signals: savedSignals }]
                                            : []),
                                        ...item.scores.map((s) => ({
                                            label: `${s.scorer}${s.scorer === shadowScorer ? ' (shadow)' : ''}`,
                                            signals: s,
                                            confidences: s.confidences,
                                        })),
                                    ]}
                                />
                            </div>
                        ) : (
                            <p className="body ng-muted">
                                No scorer has scored this article for rubric {rubricVersion} yet.
                            </p>
                        )}
                    </Card>
                    <Card>
                        <CardHeading>Your values</CardHeading>
                        {saved > 0 ? (
                            <div className="app-stack">
                                <p className="body">
                                    Saved as entry #{saved}. Your values are next to the scorers' above.
                                </p>
                                <Button href={`/admin/eval/entries/${saved}/edit`}>Edit the entry</Button>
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
                                                Save to the eval set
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
