package mediafiles

import (
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// A movie made from a book has the book's name, and the same one often comes
// out in the same year; its releases are the movie's.
func TestMovieReleaseIsNotABook(t *testing.T) {
	p := releasename.Parse("Paper.Lantern.2019.1080p.BluRay.x264-GRP", releasename.Hints{})
	book := TitleRef{ID: 1, Name: "Paper Lantern", Year: 2019, Kind: "book"}
	movie := TitleRef{ID: 2, Name: "Paper Lantern", Year: 2019, Kind: "movie"}
	if m := MatchTitle(p, []TitleRef{book, movie}); m.Title == nil || m.Title.ID != 2 {
		t.Errorf("with the movie there: %+v", m)
	}
	if m := MatchTitle(p, []TitleRef{book}); m.Title != nil {
		t.Errorf("the book took the release of a movie: %+v", m)
	}
	if NameFits(p)(book) {
		t.Error("the name fits the book")
	}
}

func TestJudgeBookReleases(t *testing.T) {
	yes, no := true, false
	const hour = 3_600_000
	lanternLen := int(13.35 * float64(hour))
	audio := func(kbps int, hours float64) int64 { return int64(float64(kbps) * 125 * hours * 3600) }
	edImogen := BookEdition{ID: 2, Format: BookAudiobook, Narrators: []string{"Imogen Vale"}, Abridged: &no, Production: "one_reader", LengthMS: &lanternLen}
	edCast := BookEdition{ID: 3, Format: BookAudiobook, Narrators: []string{"Oren Pike", "Lucia Marsh"}, Production: "full_cast", LengthMS: &lanternLen}
	lantern := TitleRef{ID: 1, Name: "The Salt Lantern", Year: 2015, Kind: "book"}
	authors := []string{"Mara Ellwood"}
	series := []BookSeriesRef{{Name: "The Tidewater Lamps", Position: "1"}}

	judgeOne := func(name string, size int64, seeders int, target BookTarget, rules PickRulesBody) (ReleaseFacts, Verdict) {
		p := releasename.Parse(name, releasename.Hints{Size: size, Book: true, BookFormat: target.Format})
		rf := ReleaseFacts{Name: name, Parse: p, Size: size, Protocol: "torrent", Seeders: &seeders}
		m, reasons := MatchBook(&rf, target)
		ss := SlotSet{Match: m, SlotIDs: []int64{10}, Out: true, MatchReasons: reasons, HandSearch: true}
		return rf, Judge(rf, ss, rules)
	}

	ebookTarget := BookTarget{Title: lantern, Format: BookEbook, Authors: authors, Series: series}
	ebookRules := EbookFirst()
	_, vEpub := judgeOne("Mara Ellwood - The Salt Lantern (2015) [EPUB]", 2_100_000, 24, ebookTarget, ebookRules)
	if !vEpub.Passed || vEpub.Step == nil || vEpub.Step.Name != "epub" {
		t.Fatalf("lantern epub failed: %+v", vEpub)
	}
	_, vAudioForEbook := judgeOne("Mara Ellwood - The Salt Lantern - Read by Imogen Vale [M4B 128kbps]", audio(128, 13.35), 31, ebookTarget, ebookRules)
	if vAudioForEbook.Passed {
		t.Fatalf("audiobook passed for ebook: %+v", vAudioForEbook)
	}
	_, vOtherAuthor := judgeOne("Hollis Grane - The Salt Lantern (2008) [EPUB]", 1_400_000, 40, ebookTarget, ebookRules)
	if vOtherAuthor.Passed {
		t.Fatalf("wrong author passed: %+v", vOtherAuthor)
	}
	_, vMovie := judgeOne("The.Salt.Lantern.2015.1080p.WEB-DL.H264-HOLYARRS", 4_000_000_000, 90, ebookTarget, ebookRules)
	if vMovie.Passed {
		t.Fatalf("movie passed for book: %+v", vMovie)
	}

	audioTarget := BookTarget{Title: lantern, Format: BookAudiobook, Authors: authors, Series: series, Picked: &edImogen, Editions: []BookEdition{edImogen, edCast}, LengthMS: lanternLen}
	audioRules := AudiobookStandard()

	rfBest, vBest := judgeOne("Mara Ellwood - The Salt Lantern (The Tidewater Lamps, Book 1) - Unabridged - Read by Imogen Vale [M4B 128kbps]", audio(128, 13.35), 31, audioTarget, audioRules)
	if !vBest.Passed || vBest.Step == nil || vBest.Step.Name != "audio_high" {
		t.Fatalf("best audiobook failed: %+v", vBest)
	}
	_, vAbridged := judgeOne("Mara Ellwood - The Salt Lantern (Abridged) - Read by Imogen Vale [M4B 128kbps]", audio(128, 5), 66, audioTarget, audioRules)
	if vAbridged.Passed {
		t.Fatalf("abridged passed when unabridged wanted: %+v", vAbridged)
	}
	_, vWrongReader := judgeOne("Mara Ellwood - The Salt Lantern - Read by Oren Pike and Lucia Marsh [M4B 128kbps]", audio(128, 14), 18, audioTarget, audioRules)
	if vWrongReader.Passed {
		t.Fatalf("wrong narrator passed: %+v", vWrongReader)
	}
	_, vDramatized := judgeOne("Mara Ellwood - The Salt Lantern [Dramatized Adaptation] [MP3 192kbps]", audio(192, 6), 22, audioTarget, audioRules)
	if vDramatized.Passed {
		t.Fatalf("dramatized passed for one_reader edition: %+v", vDramatized)
	}
	// Dramatized passes when the picked edition IS dramatized.
	edDrama := BookEdition{ID: 4, Format: BookAudiobook, Production: "dramatized"}
	dramaTarget := BookTarget{Title: lantern, Format: BookAudiobook, Authors: authors, Series: series, Picked: &edDrama, Editions: []BookEdition{edDrama}}
	_, vDramaOK := judgeOne("Mara Ellwood - The Salt Lantern [Dramatized Adaptation] [MP3 192kbps]", audio(192, 6), 22, dramaTarget, audioRules)
	if !vDramaOK.Passed {
		t.Fatalf("dramatized refused for dramatized edition: %+v", vDramaOK)
	}
	// Abridged passes when picked edition IS abridged.
	edAbr := BookEdition{ID: 5, Format: BookAudiobook, Narrators: []string{"Imogen Vale"}, Abridged: &yes}
	abrTarget := BookTarget{Title: lantern, Format: BookAudiobook, Authors: authors, Series: series, Picked: &edAbr, Editions: []BookEdition{edAbr}}
	_, vAbrOK := judgeOne("Mara Ellwood - The Salt Lantern (Abridged) - Read by Imogen Vale [M4B 128kbps]", audio(128, 5), 66, abrTarget, audioRules)
	if !vAbrOK.Passed {
		t.Fatalf("abridged refused for abridged edition: %+v", vAbrOK)
	}
	// No narrator + fake 320 kbps whose size fits 64 kbps is downgraded to audio_mid:
	// when a narration is picked it is refused (not taken automatically); with any narration it passes and loses to best.
	anyAudioTarget := BookTarget{Title: lantern, Format: BookAudiobook, Authors: authors, Series: series, Editions: []BookEdition{edImogen, edCast}, LengthMS: lanternLen}
	rfFake320, vFake320 := judgeOne("Mara Ellwood - The Salt Lantern [MP3 320kbps]", audio(64, 13.35), 9, anyAudioTarget, audioRules)
	if !vFake320.Passed || vFake320.Step == nil || vFake320.Step.Name != "audio_mid" {
		t.Fatalf("fake 320kbps: got step %v passed=%v reasons=%+v", vFake320.Step, vFake320.Passed, vFake320.Reasons)
	}
	// Collection wrapper holding one book passes (with any narration), pack holding Books 1-2 is refused.
	rfColl, vColl := judgeOne("Mara Ellwood - The Tidewater Lamps Collection - The Salt Lantern [MP3 64kbps]", audio(64, 13.35), 14, anyAudioTarget, audioRules)
	if !vColl.Passed {
		t.Fatalf("single-book collection refused: %+v", vColl)
	}
	_, vPack := judgeOne("Mara Ellwood - The Tidewater Lamps Books 1-2 - Imogen Vale [M4B 64kbps]", audio(64, 30), 27, audioTarget, audioRules)
	if vPack.Passed {
		t.Fatalf("multi-book pack passed: %+v", vPack)
	}
	// Dual-form passes for both ebook and audiobook.
	rfDual, vDualAudio := judgeOne("Mara Ellwood - The Salt Lantern (EPUB + M4B) - Imogen Vale", audio(64, 13.35), 12, audioTarget, audioRules)
	if !vDualAudio.Passed {
		t.Fatalf("dual-form refused for audiobook: %+v", vDualAudio)
	}
	// Rank puts best (M4B 128kbps unabridged) strictly first.
	rels := []ReleaseFacts{rfFake320, rfColl, rfDual, rfBest}
	vs := []Verdict{vFake320, vColl, vDualAudio, vBest}
	Rank(rels, vs, audioRules)
	if vs[3].Rank != 1 {
		t.Fatalf("expected lantern-unabridged to rank 1, got ranks: fake320=%d coll=%d dual=%d best=%d", vs[0].Rank, vs[1].Rank, vs[2].Rank, vs[3].Rank)
	}

	// Wrong volume refused.
	_, vVol := judgeOne("Mara Ellwood - The Drowned Observatory (Tidewater Lamps 2) - Imogen Vale [MP3 128kbps]", audio(128, 16.75), 11, audioTarget, audioRules)
	if vVol.Passed {
		t.Fatalf("wrong volume passed: %+v", vVol)
	}
	// Second volume: 12-part 128kbps beats 80-part 64kbps.
	obs := TitleRef{ID: 2, Name: "The Drowned Observatory", Year: 2018, Kind: "book"}
	obsTarget := BookTarget{Title: obs, Format: BookAudiobook, Authors: authors, Series: []BookSeriesRef{{Name: "The Tidewater Lamps", Position: "2"}}, Editions: []BookEdition{edImogen}}
	rf80, v80 := judgeOne("Mara Ellwood - The Drowned Observatory (Tidewater Lamps 2) - Imogen Vale [MP3 64kbps]", audio(64, 16.75), 19, obsTarget, audioRules)
	rf12, v12 := judgeOne("Mara Ellwood - The Drowned Observatory (Tidewater Lamps 2) - Imogen Vale [MP3 128kbps]", audio(128, 16.75), 11, obsTarget, audioRules)
	if !v80.Passed || !v12.Passed {
		t.Fatalf("observatory failed: v80=%v v12=%v", v80.Passed, v12.Passed)
	}
	obsRels, obsVs := []ReleaseFacts{rf80, rf12}, []Verdict{v80, v12}
	Rank(obsRels, obsVs, audioRules)
	if obsVs[1].Rank != 1 {
		t.Fatalf("expected 128kbps observatory-12 to beat 64kbps observatory-80: ranks %d vs %d", obsVs[0].Rank, obsVs[1].Rank)
	}
}

func TestJudgeBookAdversarialEdgeCases(t *testing.T) {
	no := false
	const hour = 3_600_000
	lanternLen := int(13.35 * float64(hour))
	audio := func(kbps int, hours float64) int64 { return int64(float64(kbps) * 125 * hours * 3600) }
	edImogen := BookEdition{ID: 2, Format: BookAudiobook, Narrators: []string{"Imogen Vale"}, Abridged: &no, Production: "one_reader", LengthMS: &lanternLen}
	lantern := TitleRef{ID: 1, Name: "The Salt Lantern", Year: 2015, Kind: "book"}
	authors := []string{"Mara Ellwood"}
	series := []BookSeriesRef{{Name: "The Tidewater Lamps", Position: "1"}}

	judgeOne := func(name string, size int64, target BookTarget, rules PickRulesBody) (ReleaseFacts, Verdict) {
		seeders := 20
		p := releasename.Parse(name, releasename.Hints{Size: size, Book: true, BookFormat: target.Format})
		rf := ReleaseFacts{Name: name, Parse: p, Size: size, Protocol: "torrent", Seeders: &seeders}
		m, reasons := MatchBook(&rf, target)
		ss := SlotSet{Match: m, SlotIDs: []int64{10}, Out: true, MatchReasons: reasons, HandSearch: true}
		return rf, Judge(rf, ss, rules)
	}

	ebookRules := EbookFirst()
	audioRules := AudiobookStandard()

	// 1. Colon-prefix collision: different subtitles or unknown subtitle must be refused.
	colonBook := TitleRef{ID: 11, Name: "Tidewater: The Salt Lantern", Year: 2015, Kind: "book"}
	_, vColonDiff := judgeOne("Mara Ellwood - Tidewater: The Drowned Observatory [EPUB]", 2_000_000, BookTarget{Title: colonBook, Format: BookEbook, Authors: authors}, ebookRules)
	if vColonDiff.Passed {
		t.Errorf("different subtitle after colon passed: %+v", vColonDiff)
	}
	shortBook := TitleRef{ID: 12, Name: "Tidewater", Year: 2015, Kind: "book"}
	_, vColonExtra := judgeOne("Mara Ellwood - Tidewater: The Drowned Observatory [EPUB]", 2_000_000, BookTarget{Title: shortBook, Format: BookEbook, Authors: authors}, ebookRules)
	if vColonExtra.Passed {
		t.Errorf("unknown subtitle after colon passed for bare title: %+v", vColonExtra)
	}

	// 2. Bare trailing segment must NOT be read as narrator unless it fits an edition's narrator.
	firstBook := TitleRef{ID: 13, Name: "The Tidewater Lamps", Year: 2015, Kind: "book"}
	firstTarget := BookTarget{Title: firstBook, Format: BookAudiobook, Authors: authors, Editions: []BookEdition{edImogen}, LengthMS: lanternLen}
	_, vTrailingTitle := judgeOne("Mara Ellwood - The Tidewater Lamps - Drowned Observatory [M4B]", audio(128, 13.35), firstTarget, audioRules)
	if vTrailingTitle.Passed {
		t.Errorf("second book's title mistaken for narrator passed: %+v", vTrailingTitle)
	}

	// 3. Volume checked even without a book series name.
	ebookTarget := BookTarget{Title: lantern, Format: BookEbook, Authors: authors, Series: series}
	_, vBareVol := judgeOne("Mara Ellwood - The Salt Lantern (Book 2) [EPUB]", 2_000_000, ebookTarget, ebookRules)
	if vBareVol.Passed {
		t.Errorf("(Book 2) without series name passed for book 1: %+v", vBareVol)
	}

	// 4. Common real-world name shapes MUST pass.
	goodEbooks := []string{
		"Mara.Ellwood.The.Salt.Lantern.2015.RETAIL.EPUB.eBook-GRP",
		"Mara_Ellwood_-_The_Salt_Lantern_(epub)",
		"The Salt Lantern by Mara Ellwood [EPUB]",
		"The Salt Lantern by Mara Ellwood [ENG / EPUB MOBI]",
		"The Salt Lantern - Mara Ellwood (epub)",
	}
	for _, name := range goodEbooks {
		_, v := judgeOne(name, 2_000_000, ebookTarget, ebookRules)
		if !v.Passed {
			t.Errorf("common ebook shape refused: %q -> reasons=%+v", name, v.Reasons)
		}
	}
	anyAudioTarget := BookTarget{Title: lantern, Format: BookAudiobook, Authors: authors, Series: series, Editions: []BookEdition{edImogen}, LengthMS: lanternLen}
	_, vEngM4b := judgeOne("Mara Ellwood - The Salt Lantern [ENG / M4B]", audio(128, 13.35), anyAudioTarget, audioRules)
	if !vEngM4b.Passed {
		t.Errorf("common audiobook shape refused: reasons=%+v", vEngM4b.Reasons)
	}
	// Language tag "(German)" must be read as language "de", not as a wrong title.
	enRules := EbookFirst()
	enRules.Language = LanguageRule{Wanted: []string{"en"}, OriginalOK: false}
	rfDe, vDe := judgeOne("Mara Ellwood - The Salt Lantern (German) [EPUB]", 2_000_000, ebookTarget, enRules)
	if len(rfDe.Parse.Languages) == 0 || rfDe.Parse.Languages[0] != "de" {
		t.Errorf("(German) language not read: langs=%v title=%q", rfDe.Parse.Languages, rfDe.Parse.Book.Title)
	}
	if vDe.Passed {
		t.Errorf("(German) passed when English wanted: %+v", vDe)
	}
	for _, r := range vDe.Reasons {
		if r.Rule == "wrong_title" {
			t.Errorf("(German) refused as wrong_title instead of language: %+v", vDe.Reasons)
		}
	}

	// 5. Unknown narrator when a specific narration is picked must NOT pass automatically.
	pickedAudioTarget := BookTarget{Title: lantern, Format: BookAudiobook, Authors: authors, Series: series, Picked: &edImogen, Editions: []BookEdition{edImogen}, LengthMS: lanternLen}
	_, vNoNarr := judgeOne("Mara Ellwood - The Salt Lantern [MP3 320kbps]", audio(64, 13.35), pickedAudioTarget, audioRules)
	if vNoNarr.Passed {
		t.Errorf("unknown narrator passed automatically when narration was picked: %+v", vNoNarr)
	}
}

func TestJudgeBookPickedEditionLanguage(t *testing.T) {
	ebookRules := EbookFirst()
	seeders := 10
	judgeOne := func(name string, target BookTarget) Verdict {
		p := releasename.Parse(name, releasename.Hints{Size: 2_000_000, Book: true, BookFormat: BookEbook})
		rf := ReleaseFacts{Name: name, Parse: p, Size: 2_000_000, Protocol: "torrent", Seeders: &seeders}
		m, reasons := MatchBook(&rf, target)
		return Judge(rf, SlotSet{Match: m, SlotIDs: []int64{10}, Out: true, MatchReasons: reasons}, ebookRules)
	}

	germanBook := TitleRef{ID: 50, Name: "Die Salzlaterne", Aliases: []string{"The Salt Lantern"}, Year: 2015, Kind: "book", OriginalLanguage: "de"}
	edEN := BookEdition{ID: 51, Format: BookEbook, Name: "The Salt Lantern", Language: "en-US"}
	edDE := BookEdition{ID: 52, Format: BookEbook, Name: "Die Salzlaterne", Language: "de"}
	authors := []string{"Mara Ellwood"}

	// With the English edition picked on a German-original book: English passes, German is refused.
	pickedEN := BookTarget{Title: germanBook, Format: BookEbook, Authors: authors, Picked: &edEN, Editions: []BookEdition{edDE, edEN}}
	if v := judgeOne("Mara Ellwood - The Salt Lantern [ENG / EPUB]", pickedEN); !v.Passed {
		t.Errorf("English release refused for picked English edition: %+v", v.Reasons)
	}
	if v := judgeOne("Mara Ellwood - Die Salzlaterne (German) [EPUB]", pickedEN); v.Passed {
		t.Errorf("German release passed when English edition was picked: %+v", v.Reasons)
	}

	// Without a picked edition, the book's original language (German) decides.
	anyEd := BookTarget{Title: germanBook, Format: BookEbook, Authors: authors, Editions: []BookEdition{edDE, edEN}}
	if v := judgeOne("Mara Ellwood - Die Salzlaterne (German) [EPUB]", anyEd); !v.Passed {
		t.Errorf("German release refused for German-original book with no edition picked: %+v", v.Reasons)
	}
	if v := judgeOne("Mara Ellwood - The Salt Lantern [ENG / EPUB]", anyEd); v.Passed {
		t.Errorf("English release passed for German-original book with no edition picked: %+v", v.Reasons)
	}

	// Picked edition with 3-letter code ("deu") overrides Pick rules that only want English.
	enOnlyRules := EbookFirst()
	enOnlyRules.Language = LanguageRule{Wanted: []string{"en"}, OriginalOK: false}
	edDE3 := BookEdition{ID: 53, Format: BookEbook, Name: "Die Salzlaterne", Language: "deu"}
	pickedDE3 := BookTarget{Title: germanBook, Format: BookEbook, Authors: authors, Picked: &edDE3, Editions: []BookEdition{edDE3, edEN}}
	judgeWith := func(name string, target BookTarget, rules PickRulesBody) Verdict {
		p := releasename.Parse(name, releasename.Hints{Size: 2_000_000, Book: true, BookFormat: BookEbook})
		rf := ReleaseFacts{Name: name, Parse: p, Size: 2_000_000, Protocol: "torrent", Seeders: &seeders}
		m, reasons := MatchBook(&rf, target)
		return Judge(rf, SlotSet{Match: m, SlotIDs: []int64{10}, Out: true, MatchReasons: reasons}, rules)
	}
	if v := judgeWith("Mara Ellwood - Die Salzlaterne (German) [EPUB]", pickedDE3, enOnlyRules); !v.Passed {
		t.Errorf("German release refused for picked deu edition under en-only rules: %+v", v.Reasons)
	}
	if v := judgeWith("Mara Ellwood - The Salt Lantern [ENG / EPUB]", pickedDE3, enOnlyRules); v.Passed {
		t.Errorf("English release passed when deu edition was picked under en-only rules: %+v", v.Reasons)
	}
}
