import { Button, Checkbox, SegmentedControl, TextField } from '@ds';
import { usePage } from '@inertiajs/react';
import { useEffect, useState } from 'react';

import { request } from '../lib/http';
import type { RecommendOptions } from '../types/social';
import { Dialog } from './Dialog';
import { TextArea } from './TextArea';
import { TextLink } from './TextLink';
import { TextInput } from './TextInput';

interface Props {
    /** The story to recommend; null keeps the dialog closed. */
    itemId: number | null;
    onClose: () => void;
}

/** "a@x.org, b@y.org" or one per line → the addresses. */
export function splitEmails(text: string): string[] {
    return text
        .split(/[\s,;]+/)
        .map((e) => e.trim())
        .filter(Boolean);
}

/**
 * Recommends a story to friends and up to five email addresses, with a note.
 * On the free plan a recommendation is public on the person's page, and the
 * dialog says so; the paid plan chooses between public and only the people
 * it goes to.
 */
export function RecommendDialog({ itemId, onClose }: Props) {
    const handle = usePage().props.auth.user?.handle ?? '';
    const [options, setOptions] = useState<RecommendOptions | null>(null);
    const [failed, setFailed] = useState(false);
    const [friends, setFriends] = useState<string[]>([]);
    const [filter, setFilter] = useState('');
    const [emails, setEmails] = useState('');
    const [note, setNote] = useState('');
    const [audience, setAudience] = useState('public');
    const [errors, setErrors] = useState<Record<string, string>>({});
    const [sending, setSending] = useState(false);
    const [done, setDone] = useState('');

    useEffect(() => {
        if (itemId === null) {
            return;
        }
        setOptions(null);
        setFailed(false);
        setFriends([]);
        setEmails('');
        setNote('');
        setErrors({});
        setDone('');
        void request<RecommendOptions>('GET', `/items/${itemId}/recommendation`).then((answer) => {
            if (answer.ok && answer.data) {
                setOptions(answer.data);
                setAudience(answer.data.defaultPublic ? 'public' : 'private');
            } else {
                setFailed(true);
            }
        });
    }, [itemId]);

    const toggle = (friend: string) =>
        setFriends((picked) => (picked.includes(friend) ? picked.filter((f) => f !== friend) : [...picked, friend]));

    const submit = async () => {
        setSending(true);
        const answer = await request<{ message: string }>('POST', '/recommendations', {
            itemId,
            friends,
            emails: splitEmails(emails),
            note,
            public: options?.paid ? audience === 'public' : true,
        });
        setSending(false);
        if (answer.ok && answer.data) {
            setDone(answer.data.message);
            return;
        }
        const next: Record<string, string> = {};
        for (const [field, messages] of Object.entries(answer.errors)) {
            next[field.split('.')[0]] = messages[0];
        }
        if (Object.keys(next).length === 0) {
            next.form = answer.message;
        }
        setErrors(next);
    };

    const shown = (options?.friends ?? []).filter((f) => f.includes(filter.replace(/^@/, '').toLowerCase()));

    return (
        <Dialog open={itemId !== null} title="Recommend" onClose={onClose}>
            {failed && <p className="body">This story can't be recommended.</p>}
            {!failed && !options && <p className="body ng-muted">Loading…</p>}
            {options && done && (
                <>
                    <p className="body">{done}</p>
                    <div>
                        <Button variant="primary" onClick={onClose}>
                            Done
                        </Button>
                    </div>
                </>
            )}
            {options && !done && (
                <>
                    <p className="body-strong app-break">{options.title}</p>
                    <fieldset className="app-fieldset">
                        <legend className="label">Friends</legend>
                        {options.friends.length === 0 ? (
                            <p className="meta ng-muted">
                                No friends yet. Find them on the <TextLink href="/friends">Friends</TextLink> page, or
                                send it by email.
                            </p>
                        ) : (
                            <>
                                {options.friends.length > 8 && (
                                    <TextField
                                        label="Find a friend"
                                        hideLabel
                                        placeholder="Find a friend"
                                        value={filter}
                                        onChange={(e) => setFilter(e.target.value)}
                                    />
                                )}
                                <div className="app-picklist">
                                    {shown.map((friend) => (
                                        <Checkbox
                                            key={friend}
                                            label={`@${friend}`}
                                            checked={friends.includes(friend)}
                                            onChange={() => toggle(friend)}
                                        />
                                    ))}
                                </div>
                            </>
                        )}
                        {errors.friends && (
                            <p className="meta app-error" role="alert">
                                {errors.friends}
                            </p>
                        )}
                    </fieldset>
                    <TextInput
                        label="Email addresses"
                        type="text"
                        inputMode="email"
                        autoComplete="off"
                        value={emails}
                        onChange={(e) => setEmails(e.target.value)}
                        error={errors.emails}
                        hint={`Up to ${options.maxEmails}, separated by commas. People without an account get one email with an invite; addresses are never shown to anyone.`}
                    />
                    <TextArea
                        label="Note (optional)"
                        value={note}
                        maxLength={options.maxNote}
                        onChange={(e) => setNote(e.target.value)}
                        error={errors.note}
                        hint={`${note.length} / ${options.maxNote}`}
                    />
                    {options.paid ? (
                        <div className="app-stack app-stack--tight">
                            <SegmentedControl
                                label="Who sees it"
                                options={[
                                    { value: 'public', label: 'Public' },
                                    { value: 'private', label: 'Only these people' },
                                ]}
                                value={audience}
                                onChange={setAudience}
                            />
                            <p className="meta ng-muted">
                                {audience === 'public'
                                    ? `Also on your page, @${handle}/recommends.`
                                    : 'Only the people you send it to see it.'}
                            </p>
                        </div>
                    ) : (
                        <p className="meta ng-soft">
                            {options.wasPaid
                                ? 'You are on the free plan now, so new recommendations are public again, on your page, '
                                : 'Recommendations are public on your page, '}
                            <TextLink href={`/@${handle}/recommends`}>@{handle}/recommends</TextLink>.
                            {options.wasPaid && ' The ones you sent only to some people stay that way.'}
                        </p>
                    )}
                    {errors.form && (
                        <p className="meta app-error" role="alert">
                            {errors.form}
                        </p>
                    )}
                    <div className="app-buttons">
                        <Button variant="primary" icon="send" onClick={submit} disabled={sending}>
                            Recommend
                        </Button>
                        <Button onClick={onClose}>Cancel</Button>
                    </div>
                </>
            )}
        </Dialog>
    );
}
