import { Button, Card, PageHeader } from '@ds';
import { useForm } from '@inertiajs/react';
import type { FormEvent } from 'react';

import { GuestShell } from '../../components/GuestShell';
import { TextArea } from '../../components/TextArea';
import { useServerMessage, useTexts } from '../../lib/i18n';

interface Props {
    /** The signed address the objection posts to. */
    action: string;
    party: 'reporter' | 'author';
    decision: 'hidden' | 'dismissed' | 'open';
    ground: string;
    /** The facts, for the author only. */
    statement: string;
    location: string;
    kind: string;
    decidedAt: string;
    objectedAt: string | null;
    outcome: '' | 'upheld' | 'reversed';
}

const texts = {
    en: {
        title: 'Object to a decision',
        hidden: 'We hid the content.',
        dismissed: 'We left the content as it is.',
        ground: 'Ground',
        facts: 'The facts',
        where: 'Where',
        decided: 'Decided on',
        label: 'Why is the decision wrong?',
        hint: 'A person looks at the decision again and tells you the outcome. You can object once.',
        submit: 'Send objection',
        sent: 'You objected on',
        waiting: 'We are looking at the decision again.',
        upheld: 'We looked at it again and kept the decision.',
        reversed: 'We looked at it again and reversed the decision.',
        redress:
            'You can also turn to a certified out-of-court dispute settlement body (Art. 21 DSA) or to the courts.',
    },
    de: {
        title: 'Einer Entscheidung widersprechen',
        hidden: 'Wir haben den Inhalt ausgeblendet.',
        dismissed: 'Wir haben den Inhalt stehen lassen.',
        ground: 'Grund',
        facts: 'Der Sachverhalt',
        where: 'Wo',
        decided: 'Entschieden am',
        label: 'Warum ist die Entscheidung falsch?',
        hint: 'Ein Mensch prüft die Entscheidung erneut und teilt dir das Ergebnis mit. Du kannst einmal widersprechen.',
        submit: 'Widerspruch senden',
        sent: 'Du hast widersprochen am',
        waiting: 'Wir prüfen die Entscheidung erneut.',
        upheld: 'Wir haben erneut geprüft und bleiben bei der Entscheidung.',
        reversed: 'Wir haben erneut geprüft und die Entscheidung aufgehoben.',
        redress:
            'Du kannst dich auch an eine zertifizierte außergerichtliche Streitbeilegungsstelle wenden (Art. 21 DSA) oder an die Gerichte.',
    },
};

/** The one objection to a report's decision (Art. 20 DSA), from the signed link in the decision's email. */
export default function Objection(props: Props) {
    const t = useTexts(texts);
    const message = useServerMessage();
    const form = useForm({ text: '' });

    function submit(event: FormEvent) {
        event.preventDefault();
        form.post(props.action, { preserveScroll: true });
    }

    return (
        <GuestShell title={t.title} wide>
            <PageHeader title={t.title} />
            <Card>
                <div className="app-stack">
                    <p className="body">{props.decision === 'hidden' ? t.hidden : t.dismissed}</p>
                    <dl className="app-stack app-stack--tight body ng-soft">
                        {props.ground && (
                            <div>
                                <dt className="label">{t.ground}</dt>
                                <dd>{props.ground}</dd>
                            </div>
                        )}
                        {props.statement && (
                            <div>
                                <dt className="label">{t.facts}</dt>
                                <dd>{props.statement}</dd>
                            </div>
                        )}
                        {props.location && (
                            <div>
                                <dt className="label">{t.where}</dt>
                                <dd>{props.location}</dd>
                            </div>
                        )}
                        <div>
                            <dt className="label">{t.decided}</dt>
                            <dd>{new Date(props.decidedAt).toLocaleDateString()}</dd>
                        </div>
                    </dl>
                    {props.objectedAt ? (
                        <p className="body">
                            {t.sent} {new Date(props.objectedAt).toLocaleDateString()}.{' '}
                            {props.outcome === '' ? t.waiting : props.outcome === 'upheld' ? t.upheld : t.reversed}
                        </p>
                    ) : (
                        <form onSubmit={submit} className="app-stack app-stack--tight">
                            <TextArea
                                label={t.label}
                                name="text"
                                rows={5}
                                maxLength={2000}
                                value={form.data.text}
                                onChange={(event) => form.setData('text', event.target.value)}
                                hint={message(form.errors.text) ?? t.hint}
                            />
                            <div>
                                <Button type="submit" variant="primary" disabled={form.processing}>
                                    {t.submit}
                                </Button>
                            </div>
                        </form>
                    )}
                    <p className="meta ng-muted">{t.redress}</p>
                </div>
            </Card>
        </GuestShell>
    );
}
