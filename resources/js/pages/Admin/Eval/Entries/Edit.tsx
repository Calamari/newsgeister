import { Button, Card, PageHeader } from '@ds';
import { Form } from '@inertiajs/react';

import { AdminShell } from '../../../../components/AdminShell';
import { ArticleText } from '../../../../components/ArticleText';
import { FactList } from '../../../../components/FactList';
import { CardHeading, Row } from '../../../../components/Layout';
import { RubricFields } from '../../../../components/RubricFields';
import { TextLink } from '../../../../components/TextLink';
import { useTexts } from '../../../../lib/i18n';
import type { EvalEntry, RubricForm } from '../../../../types/eval';

const texts = {
    en: {
        entry: (id: number) => `Entry #${id}`,
        all: 'All eval entries',
        source: 'Source',
        link: 'Link',
        open: 'Open the article',
        split: 'Split',
        origin: 'Origin',
        rubric: 'Rubric',
        moves: (from: string, to: string) => `${from}; saving moves it to ${to}`,
        labelledBy: 'Labelled by',
        asScored: 'Article as it was scored',
        yours: 'Your values',
        save: 'Save changes',
    },
    de: {
        entry: (id: number) => `Eintrag #${id}`,
        all: 'Alle Eval-Einträge',
        source: 'Quelle',
        link: 'Link',
        open: 'Artikel öffnen',
        split: 'Split',
        origin: 'Herkunft',
        rubric: 'Rubrik',
        moves: (from: string, to: string) => `${from}; beim Speichern wechselt er zu ${to}`,
        labelledBy: 'Gelabelt von',
        asScored: 'Der Artikel, wie er bewertet wurde',
        yours: 'Deine Werte',
        save: 'Änderungen speichern',
    },
};

interface Props {
    entry: EvalEntry & { content: string };
    form: RubricForm;
    rubricVersion: string;
}

export default function Edit({ entry, form, rubricVersion }: Props) {
    const t = useTexts(texts);

    return (
        <AdminShell title={t.entry(entry.id)}>
            <PageHeader
                title={`${t.entry(entry.id)}: ${entry.title}`}
                subtitle={<TextLink href="/admin/eval/entries">{t.all}</TextLink>}
            />
            <Card>
                <FactList
                    facts={[
                        { label: t.source, value: entry.sourceTitle || '–' },
                        {
                            label: t.link,
                            value: entry.url ? (
                                <TextLink href={entry.url} external>
                                    {t.open}
                                </TextLink>
                            ) : (
                                '–'
                            ),
                        },
                        { label: t.split, value: entry.split },
                        { label: t.origin, value: entry.origin.replace('_', ' ') },
                        {
                            label: t.rubric,
                            value:
                                entry.rubricVersion === rubricVersion
                                    ? entry.rubricVersion
                                    : t.moves(entry.rubricVersion, rubricVersion),
                        },
                        { label: t.labelledBy, value: entry.labelledBy || '–' },
                    ]}
                />
            </Card>
            <Row>
                <Card>
                    <CardHeading>{t.asScored}</CardHeading>
                    <ArticleText text={entry.content} />
                </Card>
                <Card>
                    <CardHeading>{t.yours}</CardHeading>
                    <Form action={`/admin/eval/entries/${entry.id}`} method="put">
                        {({ errors, processing }) => (
                            <div className="app-stack">
                                <RubricFields
                                    rubric={form}
                                    values={entry.expected}
                                    notes={entry.notes}
                                    errors={errors}
                                />
                                <div>
                                    <Button type="submit" variant="primary" disabled={processing}>
                                        {t.save}
                                    </Button>
                                </div>
                            </div>
                        )}
                    </Form>
                </Card>
            </Row>
        </AdminShell>
    );
}
