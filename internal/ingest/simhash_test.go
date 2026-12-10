package ingest

import (
	"strings"
	"testing"
)

const report = `The city council voted on Tuesday evening for a new night bus network. Six lines will run
between midnight and five in the morning from April, connecting the old town with the university,
the harbour and the three largest housing estates. The network is paid for by a higher parking fee
in the centre, which rises from two to three euros an hour. The transport company expects about four
thousand passengers a night and will hire forty drivers. Critics in the opposition said the fee hurts
shop owners, while the student union welcomed the plan as long overdue.

The decision ends a debate that has run for almost three years. A first proposal failed in the spring
of last year because the council could not agree on how to pay for it. Since then, the transport
company has tested two of the lines on weekends. According to its figures, the test buses were full
on most Saturday nights, and the number of taxi complaints at the main station fell by a third.

The mayor called the vote a good day for everyone who works late. Nurses, cooks and cleaners had
asked for the buses in a petition signed by more than eleven thousand people. The hospital at the
northern edge of town will get its own stop, and the night line along the river will run every
twenty minutes instead of every hour.

Shop owners in the old town are less pleased. Their association said the higher parking fee would
drive customers to the shopping centre outside the city, where parking stays free. The council
promised to review the fee after one year and to publish the passenger numbers every quarter.

The first buses will leave the central station at a quarter past midnight on the first of April.
Tickets cost the same as during the day, and monthly passes are valid at night as well.`

func TestSimhashFindsNearCopies(t *testing.T) {
	original := Simhash(report)
	copyWithTeaser := Simhash(strings.Replace(report, "Tuesday evening", "Tuesday", 1) + " Updated at 10:15.")
	other := Simhash(`Spring now arrives eleven days earlier than it did in 1990, long-term records from three
hundred weather stations show. Apple trees blossom earlier, and late frosts do more damage to the harvest,
the national weather service said in its annual report on Wednesday morning in the capital.`)

	if d := HammingDistance(original, Simhash(report)); d != 0 {
		t.Errorf("the same text differs by %d bits", d)
	}
	if d := HammingDistance(original, copyWithTeaser); d > 3 {
		t.Errorf("a lightly edited copy differs by %d bits, want at most 3", d)
	}
	if d := HammingDistance(original, other); d <= 3 {
		t.Errorf("a different story differs by only %d bits", d)
	}
}

func TestSimhashIgnoresCaseAndPunctuation(t *testing.T) {
	if Simhash("Night buses: coming soon!") != Simhash("night buses coming soon") {
		t.Error("case and punctuation change the hash")
	}
}

func TestReadingMinutes(t *testing.T) {
	tests := map[int]int{0: 1, 50: 1, 220: 1, 400: 2, 1100: 5}
	for words, want := range tests {
		if got := ReadingMinutes(words); got != want {
			t.Errorf("ReadingMinutes(%d) = %d, want %d", words, got, want)
		}
	}
}
