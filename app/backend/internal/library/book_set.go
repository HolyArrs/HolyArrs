package library

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// bookSetPages is the most pages of an author's books read, 100 books each.
const bookSetPages = 5

// BookSet is what an author's page and a series' page show: every book the
// metadata server lists, with what of it is in the Library.
type BookSet struct {
	ID       string `json:"id"` // holyarrs:<id>, or the number of one only the Library knows
	Name     string `json:"name"`
	Overview string `json:"overview,omitempty"`
	Picture  string `json:"picture,omitempty"`
	// Authors are those of a series; empty for an author.
	Authors []BookSetName `json:"authors"`
	// Groups are an author's series with the books in none last, or the one
	// series asked for. The books of each are in order.
	Groups []BookSetGroup `json:"groups"`
	// More is how many books the metadata server lists beside those here.
	More int `json:"more,omitempty"`
	// LibraryOnly: the metadata source did not answer (or lacks series lists),
	// so these are only the books in the Library.
	LibraryOnly bool `json:"library_only,omitempty"`
	// SourceNote names a known source limitation (e.g. openlibrary_no_series).
	SourceNote string `json:"source_note,omitempty"`
}

// BookSetName names an author or a series; ID opens its page.
type BookSetName struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
}

// BookSetGroup is a series with its books. The books in no series have no name.
type BookSetGroup struct {
	BookSetName
	Books []BookSetBook `json:"books"`
}

// BookSetBook is a book on an author's or a series' page.
type BookSetBook struct {
	ID       string `json:"id"` // holyarrs:<id>, what POST /books takes
	Name     string `json:"name"`
	Year     int    `json:"year,omitempty"`
	Position string `json:"position,omitempty"` // in the group's series, as written
	Poster   string `json:"poster,omitempty"`
	// OutAt is set only while the book is not out yet.
	OutAt        *time.Time `json:"out_at,omitempty"`
	OutPrecision string     `json:"out_precision,omitempty"` // day, month or year
	// Forms are the ones the metadata server knows: ebook, audiobook.
	Forms []string `json:"forms"`
	// TitleID, KeepUpToDate and Copies are of a book in the Library.
	TitleID      int64                `json:"title_id,omitempty"`
	KeepUpToDate bool                 `json:"keep_up_to_date,omitempty"`
	Copies       []mediafiles.SetCopy `json:"copies"`
	Adult        bool                 `json:"-"`

	order *float64
	out   *time.Time
}

// serverSet is what the metadata source says of an author or a series.
type serverSet struct {
	source, id, name, overview, picture string
	merged                              []string
	authors                             []metadata.BookAuthorName
	series                              []metadata.BookSeriesRow
	books                               []metadata.BookRow
	more                                int
}

// readSet asks the metadata source for an author, page by page, or a series.
func readSet(ctx context.Context, p BookSource, series bool, id string) (serverSet, error) {
	if series {
		s, err := p.Series(ctx, id)
		if err != nil {
			return serverSet{}, err
		}
		return serverSet{source: s.Source, id: s.ID, name: s.Name, overview: s.Overview, merged: s.MergedFrom, authors: s.Authors, books: s.Books}, nil
	}
	a, err := p.Author(ctx, id, 1)
	if err != nil {
		return serverSet{}, err
	}
	out := serverSet{source: a.Source, id: a.ID, name: a.Name, overview: a.Overview, picture: coverLink(p.Photo(a)), merged: a.MergedFrom, series: a.Series, books: a.Books}
	for page := 2; page <= min(a.TotalPages, bookSetPages); page++ {
		next, err := p.Author(ctx, id, page)
		if err != nil {
			break // the books read so far, and how many more there are
		}
		out.books = append(out.books, next.Books...)
	}
	out.more = max(a.TotalResults-len(out.books), 0)
	return out, nil
}

// BookSetOf reads the page of an author or a series. id is its number in the
// Library, holyarrs:<id>, or openlibrary:<OL...A>; art is a stored picture's link.
func (s *Service) BookSetOf(ctx context.Context, series bool, id string, art func([]string) []string) (BookSet, error) {
	p, err := s.books()
	if err != nil {
		return BookSet{}, err
	}
	db := s.Store.Read()
	row, _ := strconv.ParseInt(id, 10, 64)
	site, rawID := mediafiles.SplitBookRef(id)
	validNamed := (site == mediafiles.BookIDKey && metadata.ValidBookID(rawID)) ||
		(site == mediafiles.BookOpenLibraryKey && metadata.IsOpenLibraryID(rawID))
	if row <= 0 && (!validNamed || (!strings.Contains(id, ":") && !metadata.IsOpenLibraryID(id))) {
		return BookSet{}, metadata.ErrNotFound
	}
	server := rawID
	serverSite := site
	serverQualified := site + ":" + rawID
	if row > 0 {
		rows, err := mediafiles.BookSetRows(ctx, db, series, row, nil)
		if err != nil {
			return BookSet{}, err
		}
		if len(rows) == 0 {
			return BookSet{}, metadata.ErrNotFound
		}
		serverQualified = rows[0].SourceID
		serverSite, server = mediafiles.SplitBookRef(rows[0].SourceID)
	}
	active := activeBookSource(p)
	var known serverSet
	asked := metadata.ErrNotFound // a row without an id is known here only
	foreignSource := false
	if server != "" {
		switch {
		case series && active == metadata.OpenLibrarySource:
			asked = metadata.ErrBookSeriesUnavailable
		case active != "" && serverSite != active:
			// Never send one source's author/series id to a different source.
			foreignSource = true
			asked = metadata.ErrNotFound
		default:
			known, asked = readSet(ctx, p, series, server)
		}
	}
	sources := append([]string{serverQualified}, known.merged...)
	if known.id != "" {
		sources = append(sources, mediafiles.BookQualifiedID(known.source, known.id))
	}
	rows, err := mediafiles.BookSetRows(ctx, db, series, row, slices.DeleteFunc(sources, func(s string) bool { return s == "" }))
	if err != nil {
		return BookSet{}, err
	}
	ids := make([]string, len(known.books))
	for i, b := range known.books {
		ids[i] = b.ID
	}
	have, err := mediafiles.SetBooks(ctx, db, series, rows, ids)
	if err != nil {
		return BookSet{}, err
	}
	noSeries := errors.Is(asked, metadata.ErrBookSeriesUnavailable)
	if asked != nil && len(have) == 0 && !noSeries {
		return BookSet{}, asked
	}
	out := BookSet{ID: id, Name: known.name, Overview: known.overview, Picture: known.picture, Authors: []BookSetName{}, More: known.more,
		LibraryOnly: foreignSource || (asked != nil && !errors.Is(asked, metadata.ErrNotFound))}
	if noSeries {
		out.LibraryOnly = true
		out.SourceNote = "openlibrary_no_series"
	}
	if known.id != "" {
		out.ID = mediafiles.BookQualifiedID(known.source, known.id)
	}
	if out.Name == "" && len(rows) > 0 {
		out.Name = rows[0].Name
	}
	for _, a := range known.authors {
		out.Authors = append(out.Authors, BookSetName{ID: mediafiles.BookQualifiedID(known.source, a.ID), Name: a.Name})
	}
	if series && len(known.authors) == 0 {
		for _, b := range have {
			for _, a := range b.Authors {
				if n := setName(a); !slices.Contains(out.Authors, n) {
					out.Authors = append(out.Authors, n)
				}
			}
		}
	}
	rawSources := make([]string, 0, len(sources))
	for _, s := range sources {
		_, raw := mediafiles.SplitBookRef(s)
		if raw != "" {
			rawSources = append(rawSources, raw)
		}
	}
	g := setGroups{series: series, sets: rows, sources: rawSources, now: s.now()}
	if series {
		g.group(BookSetName{ID: out.ID, Name: out.Name})
	}
	for _, r := range known.series {
		g.group(BookSetName{ID: mediafiles.BookQualifiedID(known.source, r.ID), Name: r.Name})
	}
	g.fill(known.books, have, func(b metadata.BookRow) string {
		return coverLink(p.Cover(metadata.Book{ID: b.ID, Source: b.Source, Cover: b.Cover}))
	}, art)
	out.Groups = g.sorted()
	return out, nil
}

// setName names a stored author or series by the metadata source's id when it
// has one, so its page opens also when the Library holds no book of it.
func setName(r mediafiles.BookSetRow) BookSetName {
	if r.SourceID != "" {
		return BookSetName{ID: mediafiles.BookQualifiedID("", r.SourceID), Name: r.Name}
	}
	return BookSetName{ID: strconv.FormatInt(r.ID, 10), Name: r.Name}
}

// setGroups sorts the books of a BookSet into its groups.
type setGroups struct {
	series  bool
	sets    []mediafiles.BookSetRow
	sources []string // every id of the author or series asked for
	now     time.Time
	groups  []BookSetGroup
	loose   BookSetGroup
}

// group is the group with this name's id, made when it is not there.
func (g *setGroups) group(n BookSetName) *BookSetGroup {
	if n.ID == "" {
		return &g.loose
	}
	i := slices.IndexFunc(g.groups, func(x BookSetGroup) bool { return x.ID == n.ID })
	if i < 0 {
		i = len(g.groups)
		g.groups = append(g.groups, BookSetGroup{BookSetName: n, Books: []BookSetBook{}})
	}
	return &g.groups[i]
}

// fill puts the server's books in, then those only the Library has. A book in
// the Library shows its own name, cover and copies.
func (g *setGroups) fill(rows []metadata.BookRow, have []mediafiles.SetBook, cover func(metadata.BookRow) string, art func([]string) []string) {
	byID := map[string]*mediafiles.SetBook{}
	for i := range have {
		for _, id := range have[i].ServerIDs {
			byID[id] = &have[i]
		}
	}
	shown := map[int64]bool{}
	for _, r := range rows {
		mine := byID[r.ID]
		if mine != nil && shown[mine.ID] || mine == nil && r.Adult {
			continue
		}
		b := BookSetBook{ID: mediafiles.BookQualifiedID(r.Source, r.ID), Name: r.Title, Forms: []string{}, Copies: []mediafiles.SetCopy{}, Adult: r.Adult, out: musicDate(r.FirstPublished)}
		if r.HasEbook {
			b.Forms = append(b.Forms, mediafiles.BookEbook)
		}
		if r.HasAudiobook {
			b.Forms = append(b.Forms, mediafiles.BookAudiobook)
		}
		if b.out != nil {
			b.Year = b.out.Year()
			if b.out.After(g.now) {
				b.OutAt = b.out
				if exact := musicDatePrecision(r.FirstPublished); exact != nil {
					b.OutPrecision = *exact
				}
			}
		}
		if mine != nil {
			shown[mine.ID] = true
			b.own(*mine, art)
		}
		if b.Poster == "" {
			b.Poster = cover(r)
		}
		n := BookSetName{}
		if at, ok := g.place(r.Series); ok {
			n, b.Position, b.order = BookSetName{ID: bookSourceID(at.ID), Name: at.Name}, at.Position, at.Sort
		}
		g.put(n, b)
	}
	for _, m := range have {
		if shown[m.ID] || !m.Linked {
			continue
		}
		b := BookSetBook{Forms: []string{}, Copies: []mediafiles.SetCopy{}}
		if src, id := mediafiles.TitleBookRef(m.Title); id != "" {
			b.ID = mediafiles.BookQualifiedID(src, id)
		}
		b.own(m, art)
		n := BookSetName{}
		for _, at := range m.Places {
			if !g.series || slices.ContainsFunc(g.sets, func(r mediafiles.BookSetRow) bool { return r.ID == at.ID }) {
				n, b.Position, b.order = setName(at.BookSetRow), at.Position, at.Order
				break // the main series comes first
			}
		}
		g.put(n, b)
	}
}

func (g *setGroups) put(n BookSetName, b BookSetBook) {
	to := &g.loose
	if g.series {
		to = &g.groups[0]
	} else {
		to = g.group(n)
	}
	to.Books = append(to.Books, b)
}

// place is where a book stands: its place in the series asked for, or on an
// author's page in its main series, else its first.
func (g *setGroups) place(in []metadata.BookPlace) (metadata.BookPlace, bool) {
	i := slices.IndexFunc(in, func(p metadata.BookPlace) bool {
		if g.series {
			return slices.Contains(g.sources, p.ID)
		}
		return p.Main
	})
	if i < 0 && !g.series && len(in) > 0 {
		i = 0
	}
	if i < 0 {
		return metadata.BookPlace{}, false
	}
	return in[i], true
}

// own fills in what the Library knows of a book.
func (b *BookSetBook) own(m mediafiles.SetBook, art func([]string) []string) {
	b.TitleID, b.Name, b.KeepUpToDate = m.ID, m.Name, m.KeepUpToDate
	if m.Year != nil {
		b.Year = *m.Year
	}
	if art != nil {
		if links := art(m.Artwork); len(links) > 0 {
			b.Poster = links[0]
		}
	}
	if len(m.Copies) == 0 {
		return
	}
	// The copies say when the book is out for the person who keeps them.
	b.Copies, b.OutAt, b.OutPrecision = m.Copies, nil, ""
	if slices.ContainsFunc(m.Copies, func(c mediafiles.SetCopy) bool { return c.State != "soon" }) {
		return
	}
	for _, c := range m.Copies {
		if c.OutAt != nil && (b.OutAt == nil || c.OutAt.Before(*b.OutAt)) {
			b.OutAt, b.OutPrecision = c.OutAt, c.OutPrecision
		}
	}
}

// sorted are the groups that hold a book, each in order: by the place in the
// series, and by the day a book came out where there is none.
func (g *setGroups) sorted() []BookSetGroup {
	out := slices.DeleteFunc(append(g.groups, g.loose), func(x BookSetGroup) bool { return len(x.Books) == 0 })
	for _, x := range out {
		slices.SortStableFunc(x.Books, func(a, b BookSetBook) int {
			return cmp.Or(compareKnown(a.order, b.order, cmp.Compare[float64]), compareKnown(a.day(), b.day(), time.Time.Compare))
		})
	}
	return out
}

func (b BookSetBook) day() *time.Time {
	if b.out == nil && b.Year != 0 {
		last := time.Date(b.Year, 12, 31, 0, 0, 0, 0, time.UTC)
		return &last
	}
	return b.out
}

// compareKnown compares two values, one that is not known last.
func compareKnown[T any](a, b *T, by func(T, T) int) int {
	switch {
	case a != nil && b != nil:
		return by(*a, *b)
	case a != nil:
		return -1
	case b != nil:
		return 1
	}
	return 0
}
