import { Button, Card, PageHeader } from '@ds';
import { Form } from '@inertiajs/react';

import { AdminShell } from '../../../../components/AdminShell';
import { ArticleText } from '../../../../components/ArticleText';
import { FactList } from '../../../../components/FactList';
import { CardHeading, Row } from '../../../../components/Layout';
import { RubricFields } from '../../../../components/RubricFields';
import { TextLink } from '../../../../components/TextLink';
import type { EvalEntry, RubricForm } from '../../../../types/eval';

interface Props {
    entry: EvalEntry & { content: string };
    form: RubricForm;
    rubricVersion: string;
}

export default function Edit({ entry, form, rubricVersion }: Props) {
    return (
        <AdminShell title={`Entry #${entry.id}`}>
            <PageHeader
                title={`Entry #${entry.id}: ${entry.title}`}
                subtitle={<TextLink href="/admin/eval/entries">All eval entries</TextLink>}
            />
            <Card>
                <FactList
                    facts={[
                        { label: 'Source', value: entry.sourceTitle || '–' },
                        {
                            label: 'Link',
                            value: entry.url ? (
                                <TextLink href={entry.url} external>
                                    Open the article
                                </TextLink>
                            ) : (
                                '–'
                            ),
                        },
                        { label: 'Split', value: entry.split },
                        { label: 'Origin', value: entry.origin.replace('_', ' ') },
                        {
                            label: 'Rubric',
                            value:
                                entry.rubricVersion === rubricVersion
                                    ? entry.rubricVersion
                                    : `${entry.rubricVersion}; saving moves it to ${rubricVersion}`,
                        },
                        { label: 'Labelled by', value: entry.labelledBy || '–' },
                    ]}
                />
            </Card>
            <Row>
                <Card>
                    <CardHeading>Article as it was scored</CardHeading>
                    <ArticleText text={entry.content} />
                </Card>
                <Card>
                    <CardHeading>Your values</CardHeading>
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
                                        Save changes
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
