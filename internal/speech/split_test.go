package speech

import (
	"slices"
	"testing"
)

func TestSplitSentences(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"empty", "", nil},
		{"only space", " \n\t ", nil},
		{"one sentence without a mark", "Hallo Jan", []string{"Hallo Jan"}},
		{"two sentences", "Hallo Jan. How are you?", []string{"Hallo Jan.", "How are you?"}},
		{"exclamation and question", "Super! Wirklich? Ja.", []string{"Super!", "Wirklich?", "Ja."}},
		{"ellipsis", "Moment… Here it is.", []string{"Moment…", "Here it is."}},
		{"repeated marks", "Wow!!! Really?!", []string{"Wow!!!", "Really?!"}},
		{"closing quote stays", `Er sagte: "Hallo." Dann ging er.`, []string{`Er sagte: "Hallo."`, "Dann ging er."}},
		{"closing bracket stays", "Siehe oben (Teil 2.) Dann weiter.", []string{"Siehe oben (Teil 2.)", "Dann weiter."}},
		{"decimal number", "Es sind 3.5 Grad mehr.", []string{"Es sind 3.5 Grad mehr."}},
		{"domain name", "Open chat.home.subpath.de now.", []string{"Open chat.home.subpath.de now."}},
		{"german abbreviation", "Nimm z.B. den Zug. Dann geht es.", []string{"Nimm z.B. den Zug.", "Dann geht es."}},
		{"spaced abbreviation", "Nimm z. B. den Zug. Dann geht es.", []string{"Nimm z. B. den Zug.", "Dann geht es."}},
		{"english abbreviation", "Use a voice, e.g. Ryan. It works.", []string{"Use a voice, e.g. Ryan.", "It works."}},
		{"abbreviation case", "Ruf Dr. Müller an. Sofort.", []string{"Ruf Dr. Müller an.", "Sofort."}},
		{"initial", "Ask J. Smith. He knows.", []string{"Ask J. Smith.", "He knows."}},
		{"line break ends a sentence", "Erster Punkt\nSecond point", []string{"Erster Punkt", "Second point"}},
		{"blank lines", "Eins.\n\n\nZwei.", []string{"Eins.", "Zwei."}},
		{"list number joins its item", "1. Install it.\n2. Run it.", []string{"1. Install it.", "2. Run it."}},
		{"dash joins the next", "– Erstens.", []string{"– Erstens."}},
		{"trailing piece without letters", "Fertig. 42", []string{"Fertig. 42"}},
		{"only digits", "42.", []string{"42."}},
		{"umlauts and ß", "Grüße aus Köln. Straße frei.", []string{"Grüße aus Köln.", "Straße frei."}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := splitSentences(tt.in); !slices.Equal(got, tt.want) {
				t.Errorf("splitSentences(%q)\n got %q\nwant %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestCountWords(t *testing.T) {
	tests := []struct {
		in   string
		want int
	}{
		{"", 0},
		{"Hallo", 1},
		{"Hallo Jan!", 2},
		{"Es sind 3 Grad – kalt.", 4},
		{"  viele   Leerzeichen  ", 2},
	}
	for _, tt := range tests {
		if got := countWords(tt.in); got != tt.want {
			t.Errorf("countWords(%q) = %d, want %d", tt.in, got, tt.want)
		}
	}
}
