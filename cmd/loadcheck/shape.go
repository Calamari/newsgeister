package main

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
)

// Shape is the size of the seeded site. The seed and the fake feeds both
// read it, so the feeds publish at the rates the seed's history had.
type Shape struct {
	Sources int
	Items   int
	Days    int
	People  int
	// Hosts the sources are spread over: the fetcher waits between two
	// requests to one host, and a real site list has about one host per
	// source; a few hundred is enough to keep that wait out of the way.
	Hosts int
	// FeedBase is the feeds' address, with %d for the host number.
	FeedBase string
}

// weights are each source's share of the items: a few sources publish a
// lot, most publish a little (a Zipf-like tail, as news sites do).
func (s Shape) weights() []float64 {
	w := make([]float64, s.Sources)
	var sum float64
	for i := range w {
		w[i] = 1 / math.Pow(float64(i+20), 1.05)
		sum += w[i]
	}
	for i := range w {
		w[i] /= sum
	}

	return w
}

// PerDay is how many items source i publishes in a day.
func (s Shape) PerDay(i int) float64 {
	return s.weights()[i] * float64(s.Items) / float64(s.Days)
}

func (s Shape) host(i int) string {
	return fmt.Sprintf(s.FeedBase, i%s.Hosts)
}

// FeedURL is source i's feed.
func (s Shape) FeedURL(i int) string {
	return s.host(i) + fmt.Sprintf("/feed/%d.xml", i)
}

// ArticleURL is the k-th article of source i.
func (s Shape) ArticleURL(i int, k string) string {
	return s.host(i) + fmt.Sprintf("/a/%d/%s", i, k)
}

var words = strings.Fields(`city council budget vote plan school teachers strike rail station bridge
	river flood storm heat summer winter energy prices grid solar wind farm farmers harvest water
	hospital doctors nurses patients study research university students scientists climate report
	court judge ruling police election party minister parliament coalition tax reform pension
	market shares bank rates inflation company jobs factory workers union startup software data
	privacy security internet phones app platform game film music festival book museum theatre
	football league coach season team match final record player injury transfer club stadium
	airport flights tourists hotel restaurant street traffic bikes buses tram housing rent
	homes building permit neighbourhood park trees garden library art exhibition children family`)

var topical = []string{"transit", "housing", "elections", "energy", "health"}

// title makes a headline of six to ten words; a few name a topic people
// follow, so topic filters and rules have something to match.
func title(r *rand.Rand) string {
	n := 6 + r.IntN(5)
	parts := make([]string, n)
	for i := range parts {
		parts[i] = word(r)
	}
	if r.IntN(100) < 8 {
		parts[r.IntN(n)] = topical[r.IntN(len(topical))]
	}
	parts[0] = strings.ToUpper(parts[0][:1]) + parts[0][1:]

	return strings.Join(parts, " ")
}

var syllables = strings.Fields("ka ri mo ten sa lu ver da ne po stra gin fel or bu mar ti zen ha lo")

// word is a common word, or (one in two) a made-up one, so that two
// articles share only what two real ones would and duplicate detection
// finds no false matches.
func word(r *rand.Rand) string {
	if r.IntN(2) == 0 {
		return words[r.IntN(len(words))]
	}
	var b strings.Builder
	for range 2 + r.IntN(3) {
		b.WriteString(syllables[r.IntN(len(syllables))])
	}

	return b.String()
}

// sentences makes about n characters of text.
func sentences(r *rand.Rand, n int) string {
	var b strings.Builder
	for b.Len() < n {
		k := 8 + r.IntN(12)
		for j := range k {
			w := word(r)
			if j == 0 {
				w = strings.ToUpper(w[:1]) + w[1:]
			}
			b.WriteString(w)
			if j < k-1 {
				b.WriteByte(' ')
			}
		}
		b.WriteString(". ")
	}

	return strings.TrimSpace(b.String())
}
