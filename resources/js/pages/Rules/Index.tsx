import { Button, Card, PageHeader } from '@ds';
import { Deferred } from '@inertiajs/react';

import { RuleList } from '../../components/RuleList';
import { UserShell } from '../../components/UserShell';
import { useTexts } from '../../lib/i18n';
import type { RuleCount, RuleRow } from '../../types/agent';

const texts = {
    en: {
        title: 'Your rules',
        subtitle: (n: number) =>
            `${n === 1 ? '1 rule' : `${n} rules`} · made with the agent, applied before stories reach your stream`,
        talk: 'Talk to the agent',
        help: 'Untick a rule to switch it off from your next visit to the stream. Each count is what the rule would do on its own, next to your settings but none of your other rules, to the stories your stream had since the rule was made, at most 7 days back. Two rules that hide the same story both count it.',
    },
    de: {
        title: 'Deine Regeln',
        subtitle: (n: number) =>
            `${n === 1 ? '1 Regel' : `${n} Regeln`} · mit dem Agenten erstellt, angewendet, bevor Artikel deinen Stream erreichen`,
        talk: 'Mit dem Agenten sprechen',
        help: 'Nimm den Haken bei einer Regel weg, um sie ab deinem nächsten Besuch im Stream auszuschalten. Jede Zahl zeigt, was die Regel allein bewirken würde, zusammen mit deinen Einstellungen, aber ohne deine anderen Regeln, bei den Artikeln, die dein Stream seit dem Erstellen der Regel hatte, höchstens 7 Tage zurück. Wenn zwei Regeln denselben Artikel ausblenden, zählen ihn beide.',
    },
};

interface Props {
    rules: RuleRow[];
    ruleCounts?: Record<string, RuleCount>;
}

export default function Index({ rules, ruleCounts }: Props) {
    const t = useTexts(texts);

    return (
        <UserShell title={t.title} area="settings">
            <PageHeader
                title={t.title}
                subtitle={t.subtitle(rules.length)}
                actions={
                    <Button icon="agent" href="/agent">
                        {t.talk}
                    </Button>
                }
            />
            <Card>
                <Deferred data="ruleCounts" fallback={<RuleList rules={rules} />}>
                    <RuleList rules={rules} counts={ruleCounts ?? {}} />
                </Deferred>
            </Card>
            <p className="meta ng-muted">{t.help}</p>
        </UserShell>
    );
}
