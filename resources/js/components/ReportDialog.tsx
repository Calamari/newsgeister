import { Button, Checkbox, SelectField } from '@ds';
import { useState } from 'react';

import { request } from '../lib/http';
import { useTexts } from '../lib/i18n';
import { Dialog } from './Dialog';
import { TextArea } from './TextArea';
import { TextLink } from './TextLink';

const texts = {
    en: {
        reasons: {
            spam: 'Spam or advertising',
            harassment: 'Harassment or hate',
            illegal: 'Illegal content',
            other: 'Something else',
        },
        comment: 'Report this comment',
        note: 'Report this note',
        thanks: 'Thanks. NewsGeister will look at it.',
        close: 'Close',
        why: 'Why?',
        details: 'Why is it illegal or against the terms? (optional)',
        goodFaith: 'I believe in good faith that this report is accurate and complete.',
        full: 'Want our confirmation and decision by email, or a fuller report? ',
        fullLink: 'Use the report form',
        send: 'Send report',
        cancel: 'Cancel',
    },
    de: {
        reasons: {
            spam: 'Spam oder Werbung',
            harassment: 'Belästigung oder Hass',
            illegal: 'Rechtswidriger Inhalt',
            other: 'Etwas anderes',
        },
        comment: 'Diesen Kommentar melden',
        note: 'Diese Notiz melden',
        thanks: 'Danke. NewsGeister sieht es sich an.',
        close: 'Schließen',
        why: 'Warum?',
        details: 'Warum ist es rechtswidrig oder gegen die Bedingungen? (freiwillig)',
        goodFaith: 'Ich bin in gutem Glauben davon überzeugt, dass diese Meldung richtig und vollständig ist.',
        full: 'Bestätigung und Entscheidung per E-Mail oder eine ausführlichere Meldung? ',
        fullLink: 'Zum Meldeformular',
        send: 'Meldung senden',
        cancel: 'Abbrechen',
    },
};

interface Props {
    /** What is reported: a recommendation's note, or one of its comments. */
    target: { recommendationId: number; commentId?: number } | null;
    onClose: () => void;
}

/** Reports a note or a comment to NewsGeister, signed in or out. Nobody else learns who reported it. */
export function ReportDialog({ target, onClose }: Props) {
    const t = useTexts(texts);
    const [reason, setReason] = useState('spam');
    const [details, setDetails] = useState('');
    const [goodFaith, setGoodFaith] = useState(false);
    const [error, setError] = useState('');
    const [done, setDone] = useState(false);
    const [sending, setSending] = useState(false);

    const close = () => {
        setDone(false);
        setError('');
        setDetails('');
        setGoodFaith(false);
        onClose();
    };
    const location = typeof window === 'undefined' ? '' : window.location.href;
    const submit = async () => {
        if (!target) {
            return;
        }
        setSending(true);
        const answer = await request('POST', '/reports', { ...target, reason, details, goodFaith, location });
        setSending(false);
        if (answer.ok) {
            setDone(true);
        } else {
            setError(answer.errors.reason?.[0] ?? answer.errors.details?.[0] ?? answer.message);
        }
    };
    const form = target
        ? `/reports/new?${new URLSearchParams({
              recommendation: String(target.recommendationId),
              ...(target.commentId ? { comment: String(target.commentId) } : {}),
              location,
          }).toString()}`
        : '/reports/new';

    return (
        <Dialog
            open={target !== null}
            title={target?.commentId ? t.comment : t.note}
            closeLabel={t.close}
            onClose={close}
        >
            {done ? (
                <>
                    <p className="body">{t.thanks}</p>
                    <div>
                        <Button variant="primary" onClick={close}>
                            {t.close}
                        </Button>
                    </div>
                </>
            ) : (
                <>
                    <SelectField
                        label={t.why}
                        options={(['spam', 'harassment', 'illegal', 'other'] as const).map((value) => ({
                            value,
                            label: t.reasons[value],
                        }))}
                        value={reason}
                        onChange={(e) => setReason(e.target.value)}
                    />
                    <TextArea
                        label={t.details}
                        value={details}
                        maxLength={500}
                        onChange={(e) => setDetails(e.target.value)}
                        hint={error || undefined}
                    />
                    <Checkbox
                        label={t.goodFaith}
                        checked={goodFaith}
                        onChange={(e) => setGoodFaith(e.target.checked)}
                    />
                    <p className="meta ng-muted">
                        {t.full}
                        <TextLink href={form}>{t.fullLink}</TextLink>
                    </p>
                    <div className="app-buttons">
                        <Button variant="primary" onClick={submit} disabled={sending}>
                            {t.send}
                        </Button>
                        <Button onClick={close}>{t.cancel}</Button>
                    </div>
                </>
            )}
        </Dialog>
    );
}
