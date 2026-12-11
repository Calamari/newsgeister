import { Button, Card, PageHeader } from '@ds';
import { Deferred } from '@inertiajs/react';

import { RuleList } from '../../components/RuleList';
import { UserShell } from '../../components/UserShell';
import type { RuleCount, RuleRow } from '../../types/agent';

interface Props {
    rules: RuleRow[];
    ruleCounts?: Record<string, RuleCount>;
}

export default function Index({ rules, ruleCounts }: Props) {
    return (
        <UserShell title="Your rules" area="settings">
            <PageHeader
                title="Your rules"
                subtitle={`${rules.length === 1 ? '1 rule' : `${rules.length} rules`} · made with the agent, applied before stories reach your stream`}
                actions={
                    <Button icon="agent" href="/agent">
                        Talk to the agent
                    </Button>
                }
            />
            <Card>
                <Deferred data="ruleCounts" fallback={<RuleList rules={rules} />}>
                    <RuleList rules={rules} counts={ruleCounts ?? {}} />
                </Deferred>
            </Card>
            <p className="meta ng-muted">
                Untick a rule to switch it off from your next visit to the stream. Each count is what the rule would do
                on its own, next to your settings but none of your other rules, to the stories your stream had since the
                rule was made, at most 7 days back. Two rules that hide the same story both count it.
            </p>
        </UserShell>
    );
}
