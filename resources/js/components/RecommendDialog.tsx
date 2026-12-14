import { Button, Checkbox, SegmentedControl, TextField } from '@ds';
import { usePage } from '@inertiajs/react';
import { useEffect, useState } from 'react';

import { request } from '../lib/http';
import { useTexts } from '../lib/i18n';
import type { RecommendOptions } from '../types/social';
import { Dialog } from './Dialog';
import { TextArea } from './TextArea';
import { TextLink } from './TextLink';
import { TextInput } from './TextInput';

const texts = {
    en: {
        title: 'Recommend',
        cant: "This story can't be recommended.",
        loading: 'Loading…',
        done: 'Done',
        friends: 'Friends',
        noFriendsBefore: 'No friends yet. Find them on the',
        noFriendsLink: 'Friends',
        noFriendsAfter: 'page, or send it by email.',
        findFriend: 'Find a friend',
        emails: 'Email addresses',
        emailsHint: (max: number) =>
            `Up to ${max}, separated by commas. People without an account get one email with an invite; addresses are never shown to anyone.`,
        note: 'Note (optional)',
        whoSees: 'Who sees it',
        public: 'Public',
        private: 'Only these people',
        alsoOnPage: (handle: string) => `Also on your page, @${handle}/recommends.`,
        onlyThem: 'Only the people you send it to see it.',
        wasPaid: 'You are on the free plan now, so new recommendations are public again, on your page, ',
        publicOnPage: 'Recommendations are public on your page, ',
        stayPrivate: ' The ones you sent only to some people stay that way.',
        recommend: 'Recommend',
        cancel: 'Cancel',
    },
    de: {
        title: 'Empfehlen',
        cant: 'Dieser Artikel kann nicht empfohlen werden.',
        loading: 'Wird geladen…',
        done: 'Fertig',
        friends: 'Freunde',
        noFriendsBefore: 'Noch keine Freunde. Du findest sie auf der Seite',
        noFriendsLink: 'Freunde',
        noFriendsAfter: ', oder schick es per E-Mail.',
        findFriend: 'Freund suchen',
        emails: 'E-Mail-Adressen',
        emailsHint: (max: number) =>
            `Bis zu ${max}, durch Kommas getrennt. Menschen ohne Konto bekommen eine E-Mail mit einer Einladung; die Adressen sieht niemand.`,
        note: 'Notiz (freiwillig)',
        whoSees: 'Wer es sieht',
        public: 'Öffentlich',
        private: 'Nur diese Menschen',
        alsoOnPage: (handle: string) => `Auch auf deiner Seite, @${handle}/recommends.`,
        onlyThem: 'Nur die Menschen, an die du es schickst, sehen es.',
        wasPaid:
            'Du nutzt jetzt den kostenlosen Tarif, deshalb sind neue Empfehlungen wieder öffentlich, auf deiner Seite ',
        publicOnPage: 'Empfehlungen sind öffentlich auf deiner Seite ',
        stayPrivate: ' Die, die du nur an einige Menschen geschickt hast, bleiben so.',
        recommend: 'Empfehlen',
        cancel: 'Abbrechen',
    },
};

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
    const t = useTexts(texts);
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
        <Dialog open={itemId !== null} title={t.title} onClose={onClose}>
            {failed && <p className="body">{t.cant}</p>}
            {!failed && !options && <p className="body ng-muted">{t.loading}</p>}
            {options && done && (
                <>
                    <p className="body">{done}</p>
                    <div>
                        <Button variant="primary" onClick={onClose}>
                            {t.done}
                        </Button>
                    </div>
                </>
            )}
            {options && !done && (
                <>
                    <p className="body-strong app-break">{options.title}</p>
                    <fieldset className="app-fieldset">
                        <legend className="label">{t.friends}</legend>
                        {options.friends.length === 0 ? (
                            <p className="meta ng-muted">
                                {t.noFriendsBefore} <TextLink href="/friends">{t.noFriendsLink}</TextLink>{' '}
                                {t.noFriendsAfter}
                            </p>
                        ) : (
                            <>
                                {options.friends.length > 8 && (
                                    <TextField
                                        label={t.findFriend}
                                        hideLabel
                                        placeholder={t.findFriend}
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
                        label={t.emails}
                        type="text"
                        inputMode="email"
                        autoComplete="off"
                        value={emails}
                        onChange={(e) => setEmails(e.target.value)}
                        error={errors.emails}
                        hint={t.emailsHint(options.maxEmails)}
                    />
                    <TextArea
                        label={t.note}
                        value={note}
                        maxLength={options.maxNote}
                        onChange={(e) => setNote(e.target.value)}
                        error={errors.note}
                        hint={`${note.length} / ${options.maxNote}`}
                    />
                    {options.paid ? (
                        <div className="app-stack app-stack--tight">
                            <SegmentedControl
                                label={t.whoSees}
                                options={[
                                    { value: 'public', label: t.public },
                                    { value: 'private', label: t.private },
                                ]}
                                value={audience}
                                onChange={setAudience}
                            />
                            <p className="meta ng-muted">{audience === 'public' ? t.alsoOnPage(handle) : t.onlyThem}</p>
                        </div>
                    ) : (
                        <p className="meta ng-soft">
                            {options.wasPaid ? t.wasPaid : t.publicOnPage}
                            <TextLink href={`/@${handle}/recommends`}>@{handle}/recommends</TextLink>.
                            {options.wasPaid && t.stayPrivate}
                        </p>
                    )}
                    {errors.form && (
                        <p className="meta app-error" role="alert">
                            {errors.form}
                        </p>
                    )}
                    <div className="app-buttons">
                        <Button variant="primary" icon="send" onClick={submit} disabled={sending}>
                            {t.recommend}
                        </Button>
                        <Button onClick={onClose}>{t.cancel}</Button>
                    </div>
                </>
            )}
        </Dialog>
    );
}
