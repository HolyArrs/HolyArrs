package sources

import "testing"

func TestMusicSearchYearRequiresCapability(t *testing.T) {
	for _, year := range []int{0, 2000} {
		for _, supported := range []bool{false, true} {
			params := []string{"artist", "album"}
			if supported {
				params = append(params, "year")
			}
			caps := Caps{MusicSearch: true, Params: map[string][]string{"music": params}}
			v, _, err := searchValues(Query{Music: true, Artist: "Artist", Album: "Album", Year: year}, caps, true)
			want := ""
			if supported && year > 0 {
				want = "2000"
			}
			if err != nil || v.Get("year") != want || v.Get("artist") != "Artist" || v.Get("album") != "Album" {
				t.Fatalf("year=%d supported=%v: %v, %v", year, supported, v, err)
			}
		}
	}
}
