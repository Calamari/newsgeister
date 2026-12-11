import { Button, SelectField } from '@ds';
import { useState } from 'react';

import { request } from '../lib/http';
import { Dialog } from './Dialog';
import { TextArea } from './TextArea';

const reasons = [
    { value: 'spam', label: 'Spam or advertising' },
    { value: 'harassment', label: 'Harassment or hate' },
    { value: 'illegal', label: 'Illegal content' },
    { value: 'other', label: 'Something else' },
];

interface Props {
    /** What is reported: a recommendation's note, or one of its comments. */
    target: { recommendationId: number; commentId?: number } | null;
    onClose: () => void;
}

/** Reports a note or a comment to NewsGeister, signed in or out. Nobody else learns who reported it. */
export function ReportDialog({ target, onClose }: Props) {
    const [reason, setReason] = useState('spam');
    const [details, setDetails] = useState('');
    const [error, setError] = useState('');
    const [done, setDone] = useState(false);
    const [sending, setSending] = useState(false);

    const close = () => {
        setDone(false);
        setError('');
        setDetails('');
        onClose();
    };
    const submit = async () => {
        if (!target) {
            return;
        }
        setSending(true);
        const answer = await request('POST', '/reports', { ...target, reason, details });
        setSending(false);
        if (answer.ok) {
            setDone(true);
        } else {
            setError(answer.errors.reason?.[0] ?? answer.errors.details?.[0] ?? answer.message);
        }
    };

    return (
        <Dialog
            open={target !== null}
            title={target?.commentId ? 'Report this comment' : 'Report this note'}
            onClose={close}
        >
            {done ? (
                <>
                    <p className="body">Thanks. NewsGeister will look at it.</p>
                    <div>
                        <Button variant="primary" onClick={close}>
                            Close
                        </Button>
                    </div>
                </>
            ) : (
                <>
                    <SelectField
                        label="Why?"
                        options={reasons}
                        value={reason}
                        onChange={(e) => setReason(e.target.value)}
                    />
                    <TextArea
                        label="Anything we should know (optional)"
                        value={details}
                        maxLength={500}
                        onChange={(e) => setDetails(e.target.value)}
                        hint={error || undefined}
                    />
                    <div className="app-buttons">
                        <Button variant="primary" onClick={submit} disabled={sending}>
                            Send report
                        </Button>
                        <Button onClick={close}>Cancel</Button>
                    </div>
                </>
            )}
        </Dialog>
    );
}
