/** An article's extracted text as paragraphs, for reading it in full beside its scores. */
export function ArticleText({ text }: { text: string }) {
    const paragraphs = text.split(/\n\s*\n/).filter((p) => p.trim() !== '');
    if (paragraphs.length === 0) {
        return <p className="body ng-muted">No text was extracted.</p>;
    }

    return (
        <div className="app-article">
            {paragraphs.map((paragraph, i) => (
                <p key={i} className="body">
                    {paragraph}
                </p>
            ))}
        </div>
    );
}
