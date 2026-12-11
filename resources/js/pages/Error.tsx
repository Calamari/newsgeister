import { ErrorCard, useErrorText } from '../components/ErrorCard';
import { GuestShell } from '../components/GuestShell';

interface Props {
    error: {
        status: number;
        message: string;
    };
}

/** The error pages, in the guest pages' language and frame (ErrorCard). */
export default function Error({ error }: Props) {
    const text = useErrorText(error.status);

    return (
        <GuestShell title={`${error.status} · ${text.title}`}>
            <ErrorCard status={error.status} />
        </GuestShell>
    );
}
