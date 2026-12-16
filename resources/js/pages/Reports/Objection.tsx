import { Button, Card, PageHeader } from '@ds';
import { useForm } from '@inertiajs/react';
import type { FormEvent } from 'react';

import { GuestShell } from '../../components/GuestShell';
import { TextArea } from '../../components/TextArea';
import { useTexts } from '../../lib/i18n';
import { useFormat } from '../../lib/format';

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
    /** The party's objection to this decision, if they made one, and its outcome ('' while waiting). */
    objectedAt: string | null;
    outcome: '' | 'upheld' | 'reversed' | 'superseded';
    /** The outcome of the party's objection to an earlier decision (a reversal made this one). */
    previous: '' | 'upheld' | 'reversed' | 'superseded';
    canObject: boolean;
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
        hint: 'A person looks at the decision again and tells you the outcome. You can object to each decision once.',
        submit: 'Send objection',
        sent: (day: string) => `You objected on ${day}.`,
        waiting: 'We are looking at the decision again.',
        upheld: 'We looked at it again and kept the decision.',
        reversed: 'We looked at it again and reversed the decision.',
        superseded: 'We made a new decision on the content since, shown above.',
        newDecision: 'This is a new decision: we reversed the one you objected to. You can object to it too.',
        nothing: 'The content is shown, so there is nothing to object to.',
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
        hint: 'Ein Mensch prüft die Entscheidung erneut und teilt dir das Ergebnis mit. Du kannst jeder Entscheidung einmal widersprechen.',
        submit: 'Widerspruch senden',
        sent: (day: string) => `Du hast am ${day} widersprochen.`,
        waiting: 'Wir prüfen die Entscheidung erneut.',
        upheld: 'Wir haben erneut geprüft und bleiben bei der Entscheidung.',
        reversed: 'Wir haben erneut geprüft und die Entscheidung aufgehoben.',
        superseded: 'Wir haben seitdem neu über den Inhalt entschieden, wie oben steht.',
        newDecision:
            'Das ist eine neue Entscheidung: Wir haben die aufgehoben, der du widersprochen hast. Du kannst auch ihr widersprechen.',
        nothing: 'Der Inhalt ist sichtbar, es gibt also nichts zu widersprechen.',
        redress:
            'Du kannst dich auch an eine zertifizierte außergerichtliche Streitbeilegungsstelle wenden (Art. 21 DSA) oder an die Gerichte.',
    },
};

/** An objection to a report's decision (Art. 20 DSA), one per party and decision, from the signed link in the decision's email. */
export default function Objection(props: Props) {
    const t = useTexts(texts);
    const format = useFormat();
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
                            <dd>{format.date(props.decidedAt)}</dd>
                        </div>
                    </dl>
                    {props.previous === 'reversed' && <p className="body">{t.newDecision}</p>}
                    {props.objectedAt ? (
                        <p className="body">
                            {t.sent(format.date(props.objectedAt))}{' '}
                            {props.outcome === '' ? t.waiting : t[props.outcome]}
                        </p>
                    ) : !props.canObject ? (
                        <p className="body">{t.nothing}</p>
                    ) : (
                        <form onSubmit={submit} className="app-stack app-stack--tight">
                            <TextArea
                                label={t.label}
                                name="text"
                                rows={5}
                                maxLength={2000}
                                value={form.data.text}
                                onChange={(event) => form.setData('text', event.target.value)}
                                error={form.errors.text}
                                hint={t.hint}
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
