import { Button, Icon } from '@ds';
import type { ReactNode } from 'react';

import { useTexts } from '../lib/i18n';

const texts = {
    en: { apply: 'Apply', applied: 'Applied', quick: 'Quick answers', send: 'Send' },
    de: { apply: 'Übernehmen', applied: 'Übernommen', quick: 'Schnelle Antworten', send: 'Senden' },
};

interface ProposalProps {
    title: string;
    description: string;
    effect?: ReactNode;
    applied?: boolean;
    onApply?: () => void;
}

/**
 * The design system's ProposalOption, drawn with its own classes, with the
 * Apply button in the page's language (ProposalOption's is English only).
 */
export function ProposalChoice({ title, description, effect, applied, onApply }: ProposalProps) {
    const t = useTexts(texts);

    return (
        <div className={applied ? 'ng-proposal ng-proposal--on' : 'ng-proposal'}>
            <div className="ng-proposal__text">
                <div className="body-strong">{title}</div>
                <div className="table ng-soft">{description}</div>
                {effect && <div className="meta ng-muted">{effect}</div>}
            </div>
            <Button aria-pressed={!!applied} onClick={onApply}>
                {applied ? t.applied : t.apply}
            </Button>
        </div>
    );
}

interface ComposerProps {
    label: string;
    value: string;
    onChange: (value: string) => void;
    onSubmit: (text: string) => void;
    placeholder?: string;
    quickReplies?: string[];
}

/**
 * The design system's Composer, drawn with its own classes, with "Quick
 * answers" and the send button's name in the page's language (Composer's are
 * English only).
 */
export function AgentComposer({ label, value, onChange, onSubmit, placeholder, quickReplies }: ComposerProps) {
    const t = useTexts(texts);
    const send = (text: string) => {
        const trimmed = text.trim();
        if (trimmed) {
            onSubmit(trimmed);
        }
    };

    return (
        <div className="ng-composer">
            {quickReplies && quickReplies.length > 0 && (
                <>
                    <div className="meta ng-muted">{t.quick}</div>
                    <div className="ng-composer__chips">
                        {quickReplies.map((q) => (
                            <Button key={q} size="sm" pill onClick={() => send(q)}>
                                {q}
                            </Button>
                        ))}
                    </div>
                </>
            )}
            <form
                className="ng-composer__form"
                onSubmit={(e) => {
                    e.preventDefault();
                    send(value);
                }}
            >
                <input
                    className="ng-input body"
                    aria-label={label}
                    value={value}
                    placeholder={placeholder}
                    onChange={(e) => onChange(e.target.value)}
                />
                <button type="submit" className="ng-btn button ng-btn--primary ng-btn--square" aria-label={t.send}>
                    <Icon name="send" />
                </button>
            </form>
        </div>
    );
}
