package ingest

import "testing"

func TestCanonicalize(t *testing.T) {
	tests := map[string]string{
		"HTTPS://Example.COM:443/a/b?utm_source=x&b=2&a=1#top":             "https://example.com/a/b?a=1&b=2",
		"http://example.com:80":                                            "http://example.com/",
		"https://user:pw@example.com/a?fbclid=1&gclid=2":                   "https://example.com/a",
		"https://example.com/a?wt_mc=rss&at_medium=feed&id=4":              "https://example.com/a?id=4",
		"https://example.com:8443/a":                                       "https://example.com:8443/a",
		"https://example.com/a?mc_cid=1&ref=rss&page=2":                    "https://example.com/a?page=2&ref=rss",
		"https://example.com/view?id=7;foo":                                "https://example.com/view?id=7;foo",
		"https://example.com/view?utm_source=rss&id=7;page=2":              "https://example.com/view?id=7;page=2",
		"http://[2001:DB8::1]:80/a":                                        "http://[2001:db8::1]/a",
		"https://[2001:db8::1]:8443/a":                                     "https://[2001:db8::1]:8443/a",
		"https://www.bloomberg.com/news/a?accessToken=eyJ&utm_source=tldr": "https://www.bloomberg.com/news/a",
		"ftp://example.com/file":                                           "",
		"/relative/path":                                                   "",
		"":                                                                 "",
	}

	for in, want := range tests {
		if got := Canonicalize(in); got != want {
			t.Errorf("Canonicalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestQueriesThatNetURLRejectsKeepTheirArticle(t *testing.T) {
	first := Canonicalize("https://example.com/view?id=7;a")
	second := Canonicalize("https://example.com/view?id=8;a")
	if first == second {
		t.Errorf("both canonicalise to %q, want different URLs", first)
	}
}

func TestUsableCanonical(t *testing.T) {
	tests := []struct {
		canonical, article string
		want               bool
	}{
		{"https://example.com/story", "https://example.com/story?amp=1", true},
		{"https://example.com/", "https://example.com/story", false},
		{"https://example.com/", "https://example.com/", true},
		{"/story", "https://example.com/story", false},
	}

	for _, tt := range tests {
		if got := usableCanonical(tt.canonical, tt.article); got != tt.want {
			t.Errorf("usableCanonical(%q, %q) = %v, want %v", tt.canonical, tt.article, got, tt.want)
		}
	}
}
