# Expander for TLDR newsletter issues (tldr.tech/<edition>/<date>).
# Each section is a <section> with its name in <header><h3>; each story is an
# <article> whose first link wraps the title, followed by a teaser.

def expand(page):
    links = []
    for section in page.select("section"):
        heading = section.select_one("header h3")
        name = heading.text if heading else ""
        for article in section.select("article"):
            link = article.select_one("a[href]")
            if not link:
                continue
            title = link.text
            if "(Sponsor)" in title:
                links.append(drop(link.attr("href"), "sponsor", title = title))
                continue
            teaser = article.select_one(".newsletter-html")
            links.append(keep(
                link.attr("href"),
                title = re.sub(r"\s*\(\d+ minute read\)$", "", title),
                teaser = teaser.text if teaser else "",
                section = name,
            ))
    return links
