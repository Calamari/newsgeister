import { Card, ChatBubble, Logo, PageHeader } from '@ds';
import { Deferred, router, usePage, usePoll } from '@inertiajs/react';
import { useEffect, useState } from 'react';

import { AgentComposer, ProposalChoice } from '../../components/AgentChat';
import { CardHeading } from '../../components/Layout';
import { Notice } from '../../components/Notice';
import { RuleList } from '../../components/RuleList';
import { RecommendDialog } from '../../components/RecommendDialog';
import { StreamTile } from '../../components/StreamTile';
import { TextLink } from '../../components/TextLink';
import { UserShell } from '../../components/UserShell';
import { useTexts } from '../../lib/i18n';
import type {
    AgentMessage,
    AgentStory,
    Conversation,
    Proposal,
    QuickAnswer,
    RuleCount,
    RuleRow,
} from '../../types/agent';

const texts = {
    en: {
        openingStory: 'What is off about this story? Pick a quick answer or say it in your own words.',
        opening:
            'Tell me what you would like to change about your stream. For a single story, use “Tell the agent” on its tile.',
        title: 'Agent',
        subtitle: 'Tell it what is wrong with a story. It turns that into a rule you can switch off again.',
        aboutStory: 'You are talking about this story',
        whyShown: 'Why was it shown?',
        yourRules: 'Your rules',
        rulesNote: 'Rules run before stories reach your stream. Untick one to switch it off.',
        allRules: 'All your rules',
        name: 'NewsGeister agent',
        llm: 'A language model answers what you write. It only proposes; nothing changes until you apply it.',
        noLlm: 'Quick answers only: no language model is set up here. They are worked out from your own data.',
        working: 'The agent is working on an answer…',
        message: 'Message to the agent',
        placeholderStory: 'Say what is wrong with this kind of story',
        placeholder: 'Say what you would like to see less or more of',
        quick: 'Quick answer, worked out without a language model',
        nowInRules: 'Now in Your rules, where you can switch it off.',
    },
    de: {
        openingStory:
            'Was stimmt an diesem Artikel nicht? Wähl eine schnelle Antwort oder sag es in deinen eigenen Worten.',
        opening:
            'Sag mir, was du an deinem Stream ändern möchtest. Für einen einzelnen Artikel nimm „Dem Agenten sagen“ auf seiner Kachel.',
        title: 'Agent',
        subtitle:
            'Sag ihm, was an einem Artikel nicht stimmt. Er macht daraus eine Regel, die du wieder ausschalten kannst.',
        aboutStory: 'Du sprichst über diesen Artikel',
        whyShown: 'Warum wurde er gezeigt?',
        yourRules: 'Deine Regeln',
        rulesNote: 'Regeln greifen, bevor Artikel deinen Stream erreichen. Nimm den Haken weg, um eine auszuschalten.',
        allRules: 'Alle deine Regeln',
        name: 'NewsGeister-Agent',
        llm: 'Ein Sprachmodell antwortet auf das, was du schreibst. Es macht nur Vorschläge; nichts ändert sich, bevor du einen übernimmst.',
        noLlm: 'Nur schnelle Antworten: Hier ist kein Sprachmodell eingerichtet. Die Antworten werden aus deinen eigenen Daten berechnet.',
        working: 'Der Agent arbeitet an einer Antwort…',
        message: 'Nachricht an den Agenten',
        placeholderStory: 'Sag, was an dieser Art von Artikel nicht stimmt',
        placeholder: 'Sag, wovon du weniger oder mehr sehen möchtest',
        quick: 'Schnelle Antwort, ohne Sprachmodell berechnet',
        nowInRules: 'Jetzt in deinen Regeln, wo du sie ausschalten kannst.',
    },
};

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
    const t = useTexts(texts);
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

    const opening = story ? t.openingStory : t.opening;

    return (
        <UserShell title={t.title} area="agent">
            <PageHeader title={t.title} subtitle={t.subtitle} />
            <div className="app-columns">
                <div className="app-stack">
                    {story && (
                        <div className="app-stack app-stack--tight">
                            <p className="meta ng-muted">{t.aboutStory}</p>
                            <StreamTile
                                story={story}
                                variant="tall"
                                agent={false}
                                whyLabel={t.whyShown}
                                showWhyEverywhere
                                onRecommend={setRecommending}
                            />
                        </div>
                    )}
                    <Card>
                        <CardHeading>{t.yourRules}</CardHeading>
                        <Deferred data="ruleCounts" fallback={<RuleList rules={rules} />}>
                            <RuleList rules={rules} counts={ruleCounts ?? {}} />
                        </Deferred>
                        <p className="meta ng-muted">
                            {t.rulesNote} <TextLink href="/rules">{t.allRules}</TextLink>
                        </p>
                    </Card>
                </div>
                <Card className="app-columns__main">
                    <div className="app-agenthead">
                        <Logo wordmark={false} size={32} />
                        <div>
                            <p className="body-strong">{t.name}</p>
                            <p className="meta ng-muted">{llm ? t.llm : t.noLlm}</p>
                        </div>
                    </div>
                    <div className="app-conversation ng-chat" aria-live="polite">
                        <ChatBubble from="agent">{opening}</ChatBubble>
                        {conversation?.messages.map((message) => (
                            <Message key={message.id} message={message} apply={apply} />
                        ))}
                        {pending && <p className="meta ng-muted">{t.working}</p>}
                    </div>
                    {(errors.text || errors.proposal) && (
                        <Notice status="warn">{errors.text || errors.proposal}</Notice>
                    )}
                    <AgentComposer
                        label={t.message}
                        value={text}
                        onChange={setText}
                        onSubmit={(message) => !sending && !pending && send(message)}
                        placeholder={story ? t.placeholderStory : t.placeholder}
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
    const t = useTexts(texts);
    if (message.role === 'person' || message.role === 'choice') {
        return <ChatBubble from="user">{message.body}</ChatBubble>;
    }
    if (message.role === 'notice') {
        return <p className="meta ng-muted">{message.body}</p>;
    }

    return (
        <div className="app-turn">
            {message.role === 'quick' && <p className="caption ng-muted">{t.quick}</p>}
            {message.body && <ChatBubble from="agent">{message.body}</ChatBubble>}
            {message.proposals.length > 0 && (
                <div className="app-proposals">
                    {message.proposals.map((proposal, i) => (
                        <ProposalChoice
                            key={`${message.id}-${i}`}
                            title={proposal.title}
                            description={proposal.description}
                            effect={
                                proposal.applied && proposal.kind === 'rule'
                                    ? `${proposal.effect} ${t.nowInRules}`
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
