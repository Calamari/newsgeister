import { Card, ChatBubble, Composer, Logo, PageHeader, ProposalOption } from '@ds';
import { Deferred, router, usePage, usePoll } from '@inertiajs/react';
import { useEffect, useState } from 'react';

import { CardHeading } from '../../components/Layout';
import { Notice } from '../../components/Notice';
import { RuleList } from '../../components/RuleList';
import { RecommendDialog } from '../../components/RecommendDialog';
import { StreamTile } from '../../components/StreamTile';
import { TextLink } from '../../components/TextLink';
import { UserShell } from '../../components/UserShell';
import type {
    AgentMessage,
    AgentStory,
    Conversation,
    Proposal,
    QuickAnswer,
    RuleCount,
    RuleRow,
} from '../../types/agent';

interface Props {
    conversation: Conversation | null;
    story: AgentStory | null;
    quickAnswers: QuickAnswer[];
    /** Whether the language model agent answers written messages. */
    llm: boolean;
    rules: RuleRow[];
    ruleCounts?: Record<string, RuleCount>;
}

export default function Index({ conversation, story, quickAnswers, llm, rules, ruleCounts }: Props) {
    const { errors } = usePage<{ errors: Record<string, string> }>().props;
    const [text, setText] = useState('');
    const [sending, setSending] = useState(false);
    const [recommending, setRecommending] = useState<number | null>(null);
    const pending = conversation?.state === 'pending';

    const { start, stop } = usePoll(1500, { only: ['conversation', 'rules'] }, { autoStart: false });
    useEffect(() => {
        if (pending) {
            start();
        } else {
            stop();
        }
    }, [pending, start, stop]);

    const send = (message: string) => {
        const quick = quickAnswers.find((q) => q.label === message);
        router.post(
            '/agent/messages',
            {
                conversation: conversation?.id ?? 0,
                item: story?.id ?? 0,
                text: quick ? '' : message,
                quick: quick?.key ?? '',
            },
            {
                preserveScroll: true,
                onStart: () => setSending(true),
                onFinish: () => setSending(false),
                onSuccess: () => setText(''),
            },
        );
    };

    const apply = (message: AgentMessage, index: number, proposal: Proposal) => {
        if (proposal.applied || (proposal.confirm && !window.confirm(proposal.confirm))) {
            return;
        }
        router.post(
            '/agent/applications',
            { message: message.id, proposal: index, confirmed: !!proposal.confirm },
            { preserveScroll: true, only: ['conversation', 'rules', 'ruleCounts', 'errors'] },
        );
    };

    const opening = story
        ? 'What is off about this story? Pick a quick answer or say it in your own words.'
        : 'Tell me what you would like to change about your stream. For a single story, use “Tell the agent” on its tile.';

    return (
        <UserShell title="Agent" area="agent">
            <PageHeader
                title="Agent"
                subtitle="Tell it what is wrong with a story. It turns that into a rule you can switch off again."
            />
            <div className="app-columns">
                <div className="app-stack">
                    {story && (
                        <div className="app-stack app-stack--tight">
                            <p className="meta ng-muted">You are talking about this story</p>
                            <StreamTile
                                story={story}
                                variant="tall"
                                agent={false}
                                whyLabel="Why was it shown?"
                                showWhyEverywhere
                                onRecommend={setRecommending}
                            />
                        </div>
                    )}
                    <Card>
                        <CardHeading>Your rules</CardHeading>
                        <Deferred data="ruleCounts" fallback={<RuleList rules={rules} />}>
                            <RuleList rules={rules} counts={ruleCounts ?? {}} />
                        </Deferred>
                        <p className="meta ng-muted">
                            Rules run before stories reach your stream. Untick one to switch it off.{' '}
                            <TextLink href="/rules">All your rules</TextLink>
                        </p>
                    </Card>
                </div>
                <Card className="app-columns__main">
                    <div className="app-agenthead">
                        <Logo wordmark={false} size={32} />
                        <div>
                            <p className="body-strong">NewsGeister agent</p>
                            <p className="meta ng-muted">
                                {llm
                                    ? 'A language model answers what you write. It only proposes; nothing changes until you apply it.'
                                    : 'Quick answers only: no language model is set up here. They are worked out from your own data.'}
                            </p>
                        </div>
                    </div>
                    <div className="app-conversation ng-chat" aria-live="polite">
                        <ChatBubble from="agent">{opening}</ChatBubble>
                        {conversation?.messages.map((message) => (
                            <Message key={message.id} message={message} apply={apply} />
                        ))}
                        {pending && <p className="meta ng-muted">The agent is working on an answer…</p>}
                    </div>
                    {(errors.text || errors.proposal) && (
                        <Notice status="warn">{errors.text || errors.proposal}</Notice>
                    )}
                    <Composer
                        label="Message to the agent"
                        value={text}
                        onChange={setText}
                        onSubmit={(message) => !sending && !pending && send(message)}
                        placeholder={
                            story
                                ? 'Say what is wrong with this kind of story'
                                : 'Say what you would like to see less or more of'
                        }
                        quickReplies={quickAnswers.map((q) => q.label)}
                    />
                </Card>
            </div>
            <RecommendDialog itemId={recommending} onClose={() => setRecommending(null)} />
        </UserShell>
    );
}

function Message({
    message,
    apply,
}: {
    message: AgentMessage;
    apply: (message: AgentMessage, index: number, proposal: Proposal) => void;
}) {
    if (message.role === 'person' || message.role === 'choice') {
        return <ChatBubble from="user">{message.body}</ChatBubble>;
    }
    if (message.role === 'notice') {
        return <p className="meta ng-muted">{message.body}</p>;
    }

    return (
        <div className="app-turn">
            {message.role === 'quick' && (
                <p className="caption ng-muted">Quick answer, worked out without a language model</p>
            )}
            {message.body && <ChatBubble from="agent">{message.body}</ChatBubble>}
            {message.proposals.length > 0 && (
                <div className="app-proposals">
                    {message.proposals.map((proposal, i) => (
                        <ProposalOption
                            key={`${message.id}-${i}`}
                            title={proposal.title}
                            description={proposal.description}
                            effect={
                                proposal.applied && proposal.kind === 'rule'
                                    ? `${proposal.effect} Now in Your rules, where you can switch it off.`
                                    : proposal.effect
                            }
                            applied={proposal.applied}
                            onApply={() => apply(message, i, proposal)}
                        />
                    ))}
                </div>
            )}
        </div>
    );
}
