import type { StreamStory } from './stream';

/** An option the agent offers; only the person's Apply acts on it. */
export interface Proposal {
    kind: 'rule' | 'just_this_one' | 'strong_only' | 'unsubscribe';
    title: string;
    /** The rule in plain words, written by the server. */
    description: string;
    /** What it would have done over the last 7 days. */
    effect: string;
    /** Asked before applying, for what can't be undone here. */
    confirm?: string;
    applied: boolean;
}

/** person: the person's message; agent: the language model agent; quick: a quick answer worked out without a model; notice: a note from the app. */
export interface AgentMessage {
    id: number;
    role: 'person' | 'choice' | 'agent' | 'quick' | 'notice';
    body: string;
    proposals: Proposal[];
    createdAt: string;
}

export interface Conversation {
    id: number;
    /** pending while the agent's reply is on its way. */
    state: 'idle' | 'pending' | 'failed';
    messages: AgentMessage[];
}

export interface AgentStory extends StreamStory {
    sourceId: number;
}

export interface QuickAnswer {
    key: string;
    label: string;
}

/** One of the person's rules. */
export interface RuleRow {
    id: number;
    name: string;
    explanation: string;
    enabled: boolean;
    createdAt: string;
    /**
     * What the rule's labels wait for, or empty: "label “Coin hype” turned
     * off: matches nothing until it is back on", "waits for labelling",
     * "checking the last 7 days: 120 of 900 stories", in the page's language.
     */
    status: string;
    /** Whether the status is a label turned off: then no count comes. */
    labelOff: boolean;
}

/**
 * What a rule would do on its own (next to the Settings filters, without the
 * other rules) to the stories since it was made, at most 7 days back.
 */
export interface RuleCount {
    hidden: number;
    shown: number;
    lowered: number;
    raised: number;
    since: string;
    /** "would hide 11 stories since". */
    text: string;
}
