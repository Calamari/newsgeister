import { Button, Card, Checkbox, OptionCard, PageHeader, SelectField, Slider, TextField } from '@ds';
import { useForm } from '@inertiajs/react';
import type { FormEvent } from 'react';

import { HandleField } from '../../components/HandleField';
import { CardHeading } from '../../components/Layout';
import { UserShell } from '../../components/UserShell';

interface Settings {
    handle: string;
    email: string;
    factsMin: number;
    hypeMax: number;
    aiMax: number;
    showWhyEverywhere: boolean;
    summaryLanguage: string;
    summaryLength: string;
}

interface Props {
    settings: Settings;
    languages: { value: string; label: string }[];
    plan: string;
}

const lengths = [
    { value: 'what', label: 'What happened, one line' },
    { value: 'what_and_why', label: 'What and why, two lines' },
];

export default function Show({ settings, languages, plan }: Props) {
    const form = useForm<Settings>(settings);

    function submit(event: FormEvent) {
        event.preventDefault();
        form.put('/settings', { preserveScroll: true });
    }

    return (
        <UserShell title="Settings" area="settings">
            <form onSubmit={submit} className="app-stack">
                <PageHeader
                    title="Settings"
                    subtitle="Your handle and how stories are ranked and summarised"
                    actions={
                        <Button type="submit" variant="primary" disabled={form.processing}>
                            Save changes
                        </Button>
                    }
                />
                <div className="app-columns">
                    <div className="app-stack">
                        <Card>
                            <CardHeading>Profile</CardHeading>
                            <div className="app-stack">
                                <HandleField
                                    initial={settings.handle}
                                    error={form.errors.handle}
                                    hint="Others see only your handle. After a change, the old one stays yours for 90 days."
                                    onValueChange={(value) => form.setData('handle', value)}
                                />
                                <TextField
                                    label="Email"
                                    name="email"
                                    type="email"
                                    autoComplete="email"
                                    value={form.data.email}
                                    onChange={(event) => form.setData('email', event.target.value)}
                                    hint={form.errors.email ?? 'Never shown to other people.'}
                                />
                            </div>
                        </Card>
                        <Card id="plan">
                            <CardHeading>Plan</CardHeading>
                            <div className="app-stack">
                                <p className="body ng-soft">
                                    You are on <span className="body-strong">{plan === 'free' ? 'Free' : plan}</span>:
                                    every feature of this first version, with ads later on.
                                </p>
                                <p className="body ng-soft">
                                    The private plan will add no ads, more presentation styles and a private feed.
                                </p>
                                <div>
                                    <Button variant="primary" disabled>
                                        Go ad-free · Coming soon
                                    </Button>
                                </div>
                            </div>
                        </Card>
                    </div>
                    <div className="app-stack">
                        <Card>
                            <CardHeading>Ranking and signals</CardHeading>
                            <div className="app-stack">
                                <Slider
                                    label="Hide stories with facts below"
                                    value={form.data.factsMin}
                                    onChange={(value) => form.setData('factsMin', value)}
                                />
                                <Slider
                                    label="Turn down stories with hype above"
                                    value={form.data.hypeMax}
                                    onChange={(value) => form.setData('hypeMax', value)}
                                />
                                <Slider
                                    label="Hide stories with AI above"
                                    value={form.data.aiMax}
                                    onChange={(value) => form.setData('aiMax', value)}
                                />
                                {(form.errors.factsMin || form.errors.hypeMax || form.errors.aiMax) && (
                                    <p className="meta ng-muted">
                                        {form.errors.factsMin ?? form.errors.hypeMax ?? form.errors.aiMax}
                                    </p>
                                )}
                                <p className="meta ng-muted">
                                    With these settings a story needs facts of at least {form.data.factsMin}, is ranked
                                    lower once hype passes {form.data.hypeMax} and disappears when AI passes{' '}
                                    {form.data.aiMax}. Stories that are not scored yet are shown and ranked by time.
                                </p>
                                <Checkbox
                                    label='Show "Why?" on every tile'
                                    checked={form.data.showWhyEverywhere}
                                    onChange={(event) => form.setData('showWhyEverywhere', event.target.checked)}
                                />
                            </div>
                        </Card>
                        <Card>
                            <CardHeading>Summaries</CardHeading>
                            <div className="app-fields">
                                <SelectField
                                    label="Language"
                                    options={languages}
                                    value={form.data.summaryLanguage}
                                    onChange={(event) => form.setData('summaryLanguage', event.target.value)}
                                />
                                <SelectField
                                    label="Length"
                                    options={lengths}
                                    value={form.data.summaryLength}
                                    onChange={(event) => form.setData('summaryLength', event.target.value)}
                                />
                            </div>
                        </Card>
                        <Card>
                            <CardHeading>Presentation</CardHeading>
                            <div className="app-options">
                                <OptionCard name="presentation" title="Mosaic tiles" description="Current" selected />
                                <OptionCard name="presentation" title="Even grid" locked />
                                <OptionCard name="presentation" title="Compact list" locked />
                            </div>
                        </Card>
                    </div>
                </div>
            </form>
        </UserShell>
    );
}
