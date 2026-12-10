import { Card, PageHeader } from '@ds';

import { CardHeading } from '../components/Layout';
import { UserShell, type Area } from '../components/UserShell';

interface Props {
    area: Area;
    title: string;
    text: string;
}

export default function ComingSoon({ area, title, text }: Props) {
    return (
        <UserShell title={title} area={area}>
            <PageHeader title={title} />
            <Card>
                <CardHeading>Coming soon</CardHeading>
                <p className="body ng-soft">{text}</p>
            </Card>
        </UserShell>
    );
}
