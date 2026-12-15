import { ErrorState, useErrorText } from '../components/ErrorState';
import { GuestShell } from '../components/GuestShell';

interface Props {
    error: {
        status: number;
        message: string;
    };
}

/** The error pages, in the guest pages' language and frame (ErrorState). */
export default function Error({ error }: Props) {
    const text = useErrorText(error.status);

    return (
        <GuestShell title={`${error.status} · ${text.title}`}>
            <ErrorState status={error.status} />
        </GuestShell>
    );
}
