import { PageHeader } from '@ds';

import { UserShell } from '../../components/UserShell';

export default function Index() {
    return (
        <UserShell title="Stream" area="stream">
            <PageHeader title="Stream" />
        </UserShell>
    );
}
