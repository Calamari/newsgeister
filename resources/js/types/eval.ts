/** An article's rubric values (rubric.Signals): scores and AI likelihood 1 to 100. */
export interface Signals {
    facts_density: number | null;
    facts_sourcing: number | null;
    hype: number | null;
    ai_likelihood: number | null;
    ai_disclosed: boolean | null;
    type: string;
    labels: string[];
}

/** One scorer's values for an item, with how sure it was. */
export interface ScoreView extends Signals {
    scorer: string;
    model: string;
    confidences: Record<string, number>;
    minConfidence: number | null;
    route: 'auto' | 'review';
}

export interface Candidate {
    itemId: number;
    title: string;
    sourceTitle: string;
    url: string;
    language: string;
    publishedAt: string | null;
    detail: string;
    inEval: boolean;
}

export interface CurationItem {
    id: number;
    title: string;
    url: string;
    sourceTitle: string;
    language: string;
    publishedAt: string | null;
    contentOrigin: string;
    text: string;
    /** Empty in blind mode. */
    scores: ScoreView[] | null;
    entryIds: number[];
}

export interface EvalEntry {
    id: number;
    itemId: number | null;
    title: string;
    sourceTitle: string;
    url: string;
    language: string;
    expected: Signals;
    rubricVersion: string;
    split: 'dev' | 'test';
    origin: string;
    labelledBy: string;
    notes: string;
    createdAt: string;
    updatedAt: string;
}

export interface Choice {
    key: string;
    description: string;
}

/** The rubric as the entry form needs it. */
export interface RubricForm {
    scores: { key: 'facts_density' | 'facts_sourcing' | 'hype' | 'ai_likelihood'; label: string; levels: string[] }[];
    types: Choice[];
    labels: Choice[];
}

export interface ScoreMetrics {
    n: number;
    mae: number | null;
    within10: number | null;
}

export interface LabelMetrics {
    tp: number;
    fp: number;
    fn: number;
    precision: number | null;
    recall: number | null;
    f1: number | null;
}

export interface RunMetrics {
    entries: number;
    errors: number;
    scores: Record<string, ScoreMetrics>;
    ai_disclosed_accuracy: number | null;
    type_accuracy: number | null;
    type_n: number;
    labels: Record<string, LabelMetrics>;
    cost: number | null;
    p50_latency_ms: number | null;
    p95_latency_ms: number | null;
}

export interface EvalRun {
    id: number;
    task: string;
    scorer: string;
    model: string;
    split: string;
    rubricVersion: string;
    entries: number;
    errors: number;
    metrics: RunMetrics;
    cost: number | null;
    p50LatencyMs: number | null;
    p95LatencyMs: number | null;
    createdAt: string;
}

export interface RunResult {
    entryId: number | null;
    title: string;
    expected: Signals | null;
    predicted: Signals | null;
    latencyMs: number | null;
    error: string;
}
