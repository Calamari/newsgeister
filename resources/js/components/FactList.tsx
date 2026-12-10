import type { ReactNode } from 'react';

export interface Fact {
    label: string;
    value: ReactNode;
}

/** Label and value pairs in a wrapping grid, for the details of one record inside a `Card`. */
export function FactList({ facts }: { facts: Fact[] }) {
    return (
        <dl className="app-facts">
            {facts.map((fact) => (
                <div key={fact.label}>
                    <dt className="meta">{fact.label}</dt>
                    <dd className="body">{fact.value}</dd>
                </div>
            ))}
        </dl>
    );
}
