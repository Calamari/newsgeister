# Expanders: newsletters that link to many articles

Some feeds are newsletters: each entry is an issue that links to many articles (TLDR, for example). An **expander** turns such an issue into the articles it links to and leaves out sponsors and the newsletter's own links. Why it works this way: ADR 0012.

## Set one up

1. Add the feed as a source as usual, open it under `/admin/sources/{id}` and press **Mark as digest**. From then on, an issue that no expander can expand is held back (`failed`) instead of being shown as one article.
2. Under `/admin/expanders`, create an expander:
   - **Pages**: the issue addresses it reads, host first, such as `tldr.tech/tech/`. `*` stands for any text, and a final `$` ends the match. The pattern is matched against the issue address's host (without the port), path and query. `www.example.com` and `example.com` are different hosts.
   - **Reads**: the fetched page (the issue on the web), or the feed entry when the feed already carries the links. A feed entry is expanded without fetching its page.
   - **Only for these sources**: leave it empty to match any source whose pages match. An expander limited to a source wins over one for every source, then the longest pattern.
   - **Keep links to the digest's own site**: off by default, so links to the newsletter's archive, sign-up and sponsor pages on its own domain are dropped.
3. Its first version is the worked TLDR example. On the expander's page:
   - **Script**: edit it and **Save as new version**.
   - **Try it**: run a version on a stored issue, or fetch an address now. It shows what the pipeline keeps and drops, which links are stored already, and what the script printed. Nothing is written.
   - Back on **Script**, **Switch this version on**. Only a version that ran without error and kept links in a dry run can be switched on.
4. The next issues are expanded. **Runs** lists each run with what it kept and dropped. **Run failed pages again** queues the held-back issues of the last 30 days once a version is switched on.

## Writing a script

The script defines `expand(page)` and returns `keep(...)` and `drop(...)` results in page order. The Script tab has the API reference and the example (`internal/ingest/expand/example.star`).

```python
def expand(page):
    links = []
    for a in page.select("article a"):
        title = a.text
        if title.endswith("(Sponsor)"):
            links.append(drop(a.attr("href"), "sponsor", title = title))
        else:
            links.append(keep(a.attr("href"), title = re.sub(r" \(\d+ minute read\)$", "", title)))
    return links
```

- Starlark is a small Python dialect: no imports, classes, exceptions or f-strings.
- `node.attr("href")` returns absolute addresses.
- `drop` takes a short reason ("sponsor", "job ad"), which Runs and Try it show.
- The pipeline then drops links itself, with these reasons: `invalid` (not http(s)), `self` (the issue itself), `repeat`, `same-site` and `too many` (over 200).
- A run that keeps nothing fails, as an error does.

## The assistant

The **Assistant** tab asks a model (task `expander_draft`, Claude Sonnet) to write a new script or adapt a version.

- Pick up to three stored issues and say what to keep or drop. **The layout changed** fills in the usual request for a broken script.
- The draft is tried on those issues, and the errors are given back to the model, up to three rounds.
- The draft is saved as a version that isn't switched on. You see what changed against the version it adapted.
- A warning shows when it keeps under 90 % of the links of the last good runs.
- Read the draft, try it, then switch it on.
- It needs the Anthropic key, runs on the `discovery` queue (`make worker` runs it), and is limited to `EXPANDER_DRAFTS_PER_DAY` drafts per admin a day.
- Pages that reserve text and data mining are never sent.

## What readers see

Each kept link is an item of the newsletter's source with the issue's publication time. Its tile shows "theverge.com via TLDR Tech". When the article's page can't be read, the issue's teaser stands in, as a feed entry would. The issue itself is `expanded` and is never shown.

## When it breaks

- **An issue failed with "no expander matches this digest page"**: the pattern doesn't match its address. Compare it with the address under Runs or on the source page.
- **The expander is `failing` or `empty`**: three runs in a row failed or kept nothing (`empty` when the last one kept nothing). The layout probably changed. Ask the assistant ("The layout changed"), try the draft, switch it on, then **Run failed pages again**.
- **An issue failed with "reserves text and data mining"**: the newsletter reserves TDM for the page, so no script may read it. Nothing to fix on our side.
- **Build no huge values in a script**: steps and time are limited, memory isn't, and `'a' * 1000000000` takes one step.
- **A script is too slow**: each run may take `EXPANDER_MAX_STEPS` steps and `EXPANDER_TIMEOUT`. Select narrower elements instead of walking the whole page.

## Settings

| Setting | Default | Meaning |
| --- | --- | --- |
| `EXPANDER_MAX_STEPS` | `10000000` | Starlark steps per run |
| `EXPANDER_TIMEOUT` | `2s` | Time per run |
| `EXPANDER_DRAFTS_PER_DAY` | `20` | Assistant drafts per admin in 24 hours |

`privacy:prune` deletes runs and finished drafts after 30 days (`domain.RetainExpansionRuns`); versions stay until the expander is deleted.

```sql
-- make psql
select e.name, x.outcome, count(*) from item_expansions x join expanders e on e.id = x.expander_id group by 1, 2;
```
