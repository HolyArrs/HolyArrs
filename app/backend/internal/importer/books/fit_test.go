package books

import "testing"

// What comes with a title says nothing against it only when it is known.
func TestFitTitle(t *testing.T) {
	people, others := []string{"Mara Ellwood", "Imogen Vale"}, []string{"The Tidewater Lamps", "A Novel"}
	for _, x := range []struct {
		name, title string
		want        Fit
	}{
		{"The Salt Lantern", "The Salt Lantern", Fits},
		{"Salt Lantern (Unabridged)", "The Salt Lantern", Fits},
		{"Salt_Lantern_[64k]", "The Salt Lantern", Fits},
		{"Ellwood, Mara - The Salt Lantern", "The Salt Lantern", Fits},
		{"The Tidewater Lamps 01 - The Salt Lantern", "The Salt Lantern", Fits},
		{"The Salt Lantern: A Novel", "The Salt Lantern", Fits},
		{"The Salt Lantern (The Tidewater Lamps, Book 1)", "The Salt Lantern", Fits},
		{"The Salt Lantern: The Drowned Observatory", "The Salt Lantern", PieceFits},
		{"The Salt Lantern Companion", "The Salt Lantern", NoFit},
		{"The Night Train Collection", "Night Trains, Short Nights", NoFit},
		{"Tobias Renn - Night Trains, Short Nights", "Night Trains, Short Nights", PieceFits},
		{"", "The Salt Lantern", NoFit},
	} {
		if got := FitTitle(x.name, x.title, people, others); got != x.want {
			t.Errorf("%q as %q: %d, want %d", x.name, x.title, got, x.want)
		}
	}
}

func TestSamePerson(t *testing.T) {
	for _, x := range [][2]string{{"Ellwood, Mara", "Mara Ellwood"}, {"M. Ellwood", "Mara Ellwood"}, {"Mara J. Ellwood", "Mara Ellwood"}, {"Inés Calloway", "Ines Calloway"}, {"Plato", "Plato"}} {
		if !SamePerson(x[0], x[1]) || !SamePerson(x[1], x[0]) {
			t.Errorf("%s is not %s", x[0], x[1])
		}
	}
	for _, x := range [][2]string{{"Finch Audio", "Mara Ellwood"}, {"Nora Ellwood", "Mara Ellwood"}, {"Ellwood", "Mara Ellwood"}, {"", ""}} {
		if SamePerson(x[0], x[1]) {
			t.Errorf("%s is %s", x[0], x[1])
		}
	}
}

func TestNamesOfFolders(t *testing.T) {
	for name, want := range map[string]string{"2 - The Drowned Observatory": "2", "01. The Salt Lantern": "1", "Book 1.5 - The Ferryman's Ledger": "1.5", "The Salt Lantern": "", "1984": ""} {
		if got := LeadPlace(name); got != want {
			t.Errorf("the place of %q is %q, want %q", name, got, want)
		}
	}
	if got := NameParts("Mara Ellwood - 01 - The Salt Lantern"); len(got) != 2 || got[1] != "The Salt Lantern" {
		t.Errorf("the parts are %q", got)
	}
	if got := ShortTitle("The Salt Lantern: A Novel (Unabridged)"); got != "The Salt Lantern" {
		t.Errorf("the short title is %q", got)
	}
}
