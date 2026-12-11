import { Checkbox, SelectField } from '@ds';

import { CardHeading } from './Layout';
import type { RubricForm, Signals } from '../types/eval';
import { TextInput } from './TextInput';

interface Props {
    rubric: RubricForm;
    /** Values to start from; empty fields when absent. */
    values?: Signals;
    notes?: string;
    /** Validation errors by field name, as Inertia's Form passes them. */
    errors: Record<string, string>;
}

/**
 * The fields of an eval entry, for use inside an Inertia `Form`: the scores and
 * AI likelihood as numbers from 1 to 100 with the rubric's levels as the hint,
 * AI disclosed, the type, a checkbox per label, and a note.
 */
export function RubricFields({ rubric, values, notes, errors }: Props) {
    return (
        <div className="app-stack">
            <div className="app-fields">
                {rubric.scores.map((score) => (
                    <TextInput
                        key={score.key}
                        name={score.key}
                        label={`${score.label}, 1 to 100`}
                        type="number"
                        min={1}
                        max={100}
                        required
                        defaultValue={values?.[score.key] ?? ''}
                        error={errors[score.key]}
                        hint={`1: ${score.levels[0]} · 100: ${score.levels[score.levels.length - 1]}`}
                    />
                ))}
                <SelectField
                    name="type"
                    label="Type"
                    required
                    defaultValue={values?.type ?? ''}
                    options={[
                        { value: '', label: 'Choose a type' },
                        ...rubric.types.map((t) => ({ value: t.key, label: t.key.replace('_', ' ') })),
                    ]}
                />
            </div>
            {errors.type && <p className="meta ng-muted">{errors.type}</p>}
            <Checkbox
                name="ai_disclosed"
                value="1"
                label="The article says AI was used to write it"
                defaultChecked={values?.ai_disclosed ?? false}
            />
            <div>
                <CardHeading as="h3">Labels</CardHeading>
                <div className="app-checks">
                    {rubric.labels.map((label) => (
                        <Checkbox
                            key={label.key}
                            name="labels[]"
                            value={label.key}
                            label={label.key.replaceAll('_', ' ')}
                            description={label.description}
                            defaultChecked={values?.labels.includes(label.key) ?? false}
                        />
                    ))}
                </div>
            </div>
            <TextInput name="notes" label="Note" defaultValue={notes ?? ''} error={errors.notes} />
        </div>
    );
}
