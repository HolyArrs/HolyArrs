package arrapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// Readarr serves the Readarr v1 compatibility API under /readarr/.
// While the books switch is off, every request answers 404.
func Readarr(d Deps) http.Handler {
	h := &handler{Deps: d, side: "readarr", version: ReadarrVersion}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /system/status", h.status)
	mux.HandleFunc("GET /health", h.systemHealth)
	mux.HandleFunc("GET /diskspace", h.diskSpace)
	mux.HandleFunc("GET /rootfolder", h.readarrRootFolders)
	mux.HandleFunc("GET /qualityprofile", h.readarrQualityProfiles)
	mux.HandleFunc("GET /qualityprofile/{id}", h.readarrQualityProfile)
	mux.HandleFunc("GET /metadataprofile", h.readarrMetadataProfiles)
	mux.HandleFunc("GET /metadataprofile/{id}", h.readarrMetadataProfile)
	mux.HandleFunc("GET /tag", h.listTags)
	mux.HandleFunc("POST /tag", h.addTag)
	mux.HandleFunc("GET /author", h.readarrListAuthors)
	mux.HandleFunc("GET /author/lookup", h.readarrLookupAuthors)
	mux.HandleFunc("GET /author/{id}", h.readarrGetAuthor)
	mux.HandleFunc("GET /book", h.readarrListBooks)
	mux.HandleFunc("GET /book/lookup", h.readarrLookupBooks)
	mux.HandleFunc("GET /book/{id}", h.readarrGetBook)
	mux.HandleFunc("POST /book", h.readarrAddBook)
	mux.HandleFunc("PUT /book", h.readarrPutBook)
	mux.HandleFunc("PUT /book/{id}", h.readarrPutBook)
	mux.HandleFunc("DELETE /book/{id}", h.readarrDeleteBook)
	mux.HandleFunc("GET /bookfile", h.readarrBookFiles)
	mux.HandleFunc("GET /queue", h.queue)
	mux.HandleFunc("GET /queue/details", h.queueDetails)
	mux.HandleFunc("GET /queue/status", h.queueStatus)
	mux.HandleFunc("DELETE /queue/{id}", h.removeQueue)
	mux.HandleFunc("GET /history", h.readarrHistory)
	mux.HandleFunc("GET /wanted/missing", h.readarrWanted(false))
	mux.HandleFunc("GET /wanted/cutoff", h.readarrWanted(true))
	mux.HandleFunc("POST /command", h.command)
	mux.HandleFunc("GET /command", h.listCommands)
	mux.HandleFunc("GET /command/{id}", h.getCommand)
	mux.HandleFunc("GET /indexer", h.listIndexers)
	mux.HandleFunc("GET /indexer/schema", h.indexerSchema)
	mux.HandleFunc("GET /indexer/{id}", h.getIndexer)
	mux.HandleFunc("POST /indexer", h.addIndexer)
	mux.HandleFunc("PUT /indexer/{id}", h.putIndexer)
	mux.HandleFunc("DELETE /indexer/{id}", h.deleteIndexer)
	mux.HandleFunc("POST /indexer/test", h.testIndexer)
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { notFound(w) })
	inner := h.serve(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !startup.FeatureOn(startup.Books) {
			http.NotFound(w, r)
			return
		}
		inner.ServeHTTP(w, r)
	})
}

type readarrAuthor struct {
	ID                int64          `json:"id"`
	AuthorName        string         `json:"authorName"`
	AuthorNameLast    string         `json:"authorNameLastFirst"`
	SortName          string         `json:"sortName"`
	ForeignAuthorID   string         `json:"foreignAuthorId"`
	Overview          string         `json:"overview,omitempty"`
	Monitored         bool           `json:"monitored"`
	QualityProfileID  int64          `json:"qualityProfileId"`
	MetadataProfileID int64          `json:"metadataProfileId"`
	RootFolderPath    string         `json:"rootFolderPath,omitempty"`
	Path              string         `json:"path,omitempty"`
	Added             utc            `json:"added"`
	Statistics        map[string]any `json:"statistics"`
}

type readarrEdition struct {
	ID               int64  `json:"id"`
	BookID           int64  `json:"bookId"`
	ForeignEditionID string `json:"foreignEditionId"`
	Title            string `json:"title"`
	Monitored        bool   `json:"monitored"`
	Format           string `json:"format,omitempty"`
	PageCount        int    `json:"pageCount,omitempty"`
}

type readarrBook struct {
	ID            int64            `json:"id"`
	Title         string           `json:"title"`
	AuthorTitle   string           `json:"authorTitle"`
	ForeignBookID string           `json:"foreignBookId"`
	AuthorID      int64            `json:"authorId"`
	Monitored     bool             `json:"monitored"`
	AnyEditionOK  bool             `json:"anyEditionOk"`
	ReleaseDate   *utc             `json:"releaseDate,omitempty"`
	PageCount     int              `json:"pageCount"`
	Genres        []string         `json:"genres"`
	Overview      string           `json:"overview,omitempty"`
	Grabbed       bool             `json:"grabbed"`
	RemoteCover   string           `json:"remoteCover,omitempty"`
	Added         utc              `json:"added"`
	Author        *readarrAuthor   `json:"author,omitempty"`
	Editions      []readarrEdition `json:"editions"`
	Statistics    map[string]any   `json:"statistics"`
}

func readarrAuthorOf(r mediafiles.ReadarrAuthorRow, defaultProf int64) readarrAuthor {
	pct := 0.0
	if r.BookCount > 0 {
		pct = float64(min(r.BooksWithFiles, r.BookCount)) * 100 / float64(r.BookCount)
	}
	return readarrAuthor{
		ID:                r.ID,
		AuthorName:        r.Name,
		AuthorNameLast:    r.SortName,
		SortName:          strings.ToLower(r.SortName),
		ForeignAuthorID:   r.SourceID,
		Overview:          r.Overview,
		Monitored:         r.Monitored,
		QualityProfileID:  defaultProf,
		MetadataProfileID: 1,
		RootFolderPath:    r.RootFolder,
		Path:              r.RootFolder,
		Added:             utc(r.Added),
		Statistics: map[string]any{
			"bookCount":       r.BookCount,
			"bookFileCount":   r.BookFileCount,
			"totalBookCount":  r.BookCount,
			"sizeOnDisk":      r.SizeOnDisk,
			"percentOfBooks":  pct,
		},
	}
}

func readarrBookOf(r mediafiles.ReadarrBookRow) readarrBook {
	var rel *utc
	if r.ReleaseDate != "" {
		rd := r.ReleaseDate
		rel = utcPtr(parseTime(&rd))
	} else if r.Year > 0 {
		t := time.Date(r.Year, 1, 1, 0, 0, 0, 0, time.UTC)
		rel = utcPtr(&t)
	}
	authorTitle := strings.TrimSpace(strings.ToLower(r.AuthorSortName + " " + r.Title))
	pct := 0.0
	if r.FileCount > 0 {
		pct = 100.0
	}
	var author *readarrAuthor
	if r.AuthorID > 0 || r.AuthorName != "" {
		a := readarrAuthor{
			ID:                r.AuthorID,
			AuthorName:        r.AuthorName,
			AuthorNameLast:    r.AuthorSortName,
			SortName:          strings.ToLower(r.AuthorSortName),
			ForeignAuthorID:   r.AuthorSourceID,
			Monitored:         r.Monitored,
			QualityProfileID:  r.QualityID,
			MetadataProfileID: 1,
			RootFolderPath:    r.FolderPath,
			Added:             utc(r.Added),
			Statistics:        map[string]any{"bookCount": 1, "bookFileCount": r.FileCount, "totalBookCount": 1, "sizeOnDisk": r.SizeOnDisk, "percentOfBooks": pct},
		}
		author = &a
	}
	return readarrBook{
		ID:            r.ID,
		Title:         r.Title,
		AuthorTitle:   authorTitle,
		ForeignBookID: r.SourceID,
		AuthorID:      r.AuthorID,
		Monitored:     r.Monitored,
		AnyEditionOK:  true,
		ReleaseDate:   rel,
		PageCount:     r.PageCount,
		Genres:        r.Genres,
		Overview:      r.Overview,
		Grabbed:       r.Grabbed,
		Added:         utc(r.Added),
		Author:        author,
		Editions: []readarrEdition{{
			ID:               r.ID,
			BookID:           r.ID,
			ForeignEditionID: r.SourceID,
			Title:            r.Title,
			Monitored:        r.Monitored,
			PageCount:        r.PageCount,
		}},
		Statistics: map[string]any{
			"bookFileCount":  r.FileCount,
			"bookCount":      1,
			"totalBookCount": 1,
			"sizeOnDisk":     r.SizeOnDisk,
			"percentOfBooks": pct,
		},
	}
}

func (h *handler) defaultBookProfileID(ctx context.Context) int64 {
	rules, err := mediafiles.ReadarrPickRules(ctx, h.Store.Read())
	if err != nil || len(rules) == 0 {
		return 1
	}
	return rules[0].ID
}

func (h *handler) readarrRootFolders(w http.ResponseWriter, r *http.Request) {
	fs, err := database.Select[mediafiles.LibraryFolder](r.Context(), h.Store.Read(), "library_folders", "kind = 'book' AND stand_in = 0 ORDER BY id")
	if err != nil {
		internalError(w, err)
		return
	}
	defProf := h.defaultBookProfileID(r.Context())
	out := make([]map[string]any, 0, len(fs))
	for _, f := range fs {
		name := f.Label
		if name == "" {
			name = f.Path
		}
		v := map[string]any{
			"id":                          f.ID,
			"name":                        name,
			"path":                        f.Path,
			"accessible":                  f.Health == "ok",
			"defaultMetadataProfileId":    1,
			"defaultQualityProfileId":     defProf,
			"defaultMonitorOption":        "all",
			"defaultNewItemMonitorOption": "all",
			"isCalibreLibrary":            false,
			"unmappedFolders":             []any{},
		}
		if f.FreeSpace >= 0 {
			v["freeSpace"] = f.FreeSpace
		}
		out = append(out, v)
	}
	writeJSON(w, http.StatusOK, out)
}

func readarrProfileJSON(p mediafiles.PickRules) map[string]any {
	items := make([]map[string]any, 0, len(p.Body.Steps))
	cutoff := 1
	for i, s := range p.Body.Steps {
		qid := i + 1
		if s.Quality == p.Body.GoodEnoughAt {
			cutoff = qid
		}
		items = append(items, map[string]any{
			"quality": map[string]any{"id": qid, "name": s.Quality},
			"items":   []any{},
			"allowed": s.Allowed,
		})
	}
	return map[string]any{
		"id":             p.ID,
		"name":           p.Name,
		"upgradeAllowed": true,
		"cutoff":         cutoff,
		"items":          items,
	}
}

func (h *handler) readarrQualityProfiles(w http.ResponseWriter, r *http.Request) {
	rules, err := mediafiles.ReadarrPickRules(r.Context(), h.Store.Read())
	if err != nil {
		internalError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(rules))
	for _, p := range rules {
		out = append(out, readarrProfileJSON(p))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *handler) readarrQualityProfile(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	rules, err := mediafiles.ReadarrPickRules(r.Context(), h.Store.Read())
	if err != nil {
		internalError(w, err)
		return
	}
	for _, p := range rules {
		if p.ID == id {
			writeJSON(w, http.StatusOK, readarrProfileJSON(p))
			return
		}
	}
	notFound(w)
}

func readarrMetadataProfileObj() map[string]any {
	return map[string]any{
		"id":                  1,
		"name":                "Standard",
		"minPopularity":       0,
		"skipMissingDate":     false,
		"skipMissingIsbn":     false,
		"skipPartsAndSets":    false,
		"skipSeriesSecondary": false,
		"allowedLanguages":    "",
		"minPages":            0,
	}
}

func (h *handler) readarrMetadataProfiles(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, []map[string]any{readarrMetadataProfileObj()})
}

func (h *handler) readarrMetadataProfile(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok || id != 1 {
		notFound(w)
		return
	}
	writeJSON(w, http.StatusOK, readarrMetadataProfileObj())
}

func (h *handler) readarrListAuthors(w http.ResponseWriter, r *http.Request) {
	rows, err := mediafiles.ReadarrAuthors(r.Context(), h.Store.Read(), 0)
	if err != nil {
		internalError(w, err)
		return
	}
	defProf := h.defaultBookProfileID(r.Context())
	out := make([]readarrAuthor, 0, len(rows))
	for _, row := range rows {
		out = append(out, readarrAuthorOf(row, defProf))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *handler) readarrGetAuthor(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	rows, err := mediafiles.ReadarrAuthors(r.Context(), h.Store.Read(), id)
	if err != nil {
		internalError(w, err)
		return
	}
	if len(rows) == 0 {
		notFound(w)
		return
	}
	writeJSON(w, http.StatusOK, readarrAuthorOf(rows[0], h.defaultBookProfileID(r.Context())))
}

func (h *handler) readarrLookupAuthors(w http.ResponseWriter, r *http.Request) {
	term := strings.TrimSpace(query(r, "term"))
	if term == "" || h.Library == nil {
		writeJSON(w, http.StatusOK, []readarrAuthor{})
		return
	}
	found, err := h.Library.LookupBooks(r.Context(), term)
	if err != nil {
		internalError(w, err)
		return
	}
	seen := map[string]bool{}
	out := []readarrAuthor{}
	defProf := h.defaultBookProfileID(r.Context())
	for _, b := range found {
		for _, name := range b.Authors {
			key := strings.ToLower(strings.TrimSpace(name))
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, readarrAuthor{
				AuthorName:        name,
				AuthorNameLast:    name,
				SortName:          key,
				ForeignAuthorID:   key,
				Monitored:         true,
				QualityProfileID:  defProf,
				MetadataProfileID: 1,
				Added:             zeroDate,
				Statistics:        map[string]any{"bookCount": 0, "bookFileCount": 0, "totalBookCount": 0, "sizeOnDisk": 0, "percentOfBooks": 0.0},
			})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *handler) readarrListBooks(w http.ResponseWriter, r *http.Request) {
	authorID := atoi64(query(r, "authorId"))
	foreignID := query(r, "foreignBookId")
	if foreignID == "" {
		foreignID = query(r, "titleSlug")
	}
	rows, err := mediafiles.ReadarrBooks(r.Context(), h.Store.Read(), authorID, 0, foreignID)
	if err != nil {
		internalError(w, err)
		return
	}
	out := make([]readarrBook, 0, len(rows))
	for _, row := range rows {
		out = append(out, readarrBookOf(row))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *handler) readarrGetBook(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	rows, err := mediafiles.ReadarrBooks(r.Context(), h.Store.Read(), 0, id, "")
	if err != nil {
		internalError(w, err)
		return
	}
	if len(rows) == 0 {
		notFound(w)
		return
	}
	writeJSON(w, http.StatusOK, readarrBookOf(rows[0]))
}

func (h *handler) readarrLookupBooks(w http.ResponseWriter, r *http.Request) {
	term := strings.TrimSpace(query(r, "term"))
	if term == "" || h.Library == nil {
		writeJSON(w, http.StatusOK, []readarrBook{})
		return
	}
	found, err := h.Library.LookupBooks(r.Context(), term)
	if err != nil {
		internalError(w, err)
		return
	}
	out := make([]readarrBook, 0, len(found))
	for _, b := range found {
		bid := strings.TrimPrefix(b.ID, mediafiles.BookIDKey+":")
		var rel *utc
		if b.Year > 0 {
			t := time.Date(b.Year, 1, 1, 0, 0, 0, 0, time.UTC)
			rel = utcPtr(&t)
		}
		authorName := ""
		if len(b.Authors) > 0 {
			authorName = b.Authors[0]
		}
		var author *readarrAuthor
		if authorName != "" {
			author = &readarrAuthor{
				AuthorName:        authorName,
				AuthorNameLast:    authorName,
				SortName:          strings.ToLower(authorName),
				Monitored:         true,
				MetadataProfileID: 1,
				Added:             zeroDate,
				Statistics:        map[string]any{"bookCount": 0, "bookFileCount": 0, "totalBookCount": 0, "sizeOnDisk": 0, "percentOfBooks": 0.0},
			}
		}
		eds := make([]readarrEdition, 0, max(1, len(b.Editions)))
		for _, ed := range b.Editions {
			eds = append(eds, readarrEdition{
				ForeignEditionID: ed.ID,
				Title:            b.Name,
				Monitored:        true,
				Format:           ed.Format,
			})
		}
		if len(eds) == 0 {
			eds = append(eds, readarrEdition{ForeignEditionID: bid, Title: b.Name, Monitored: true})
		}
		out = append(out, readarrBook{
			ID:            b.TitleID,
			Title:         b.Name,
			AuthorTitle:   strings.TrimSpace(strings.ToLower(authorName + " " + b.Name)),
			ForeignBookID: bid,
			Monitored:     true,
			AnyEditionOK:  true,
			ReleaseDate:   rel,
			Genres:        []string{},
			RemoteCover:   b.Poster,
			Added:         zeroDate,
			Author:        author,
			Editions:      eds,
			Statistics:    map[string]any{"bookFileCount": 0, "bookCount": 1, "totalBookCount": 1, "sizeOnDisk": 0, "percentOfBooks": 0.0},
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *handler) readarrAddBook(w http.ResponseWriter, r *http.Request) {
	if h.Library == nil {
		message(w, http.StatusServiceUnavailable, "library is not available")
		return
	}
	var in struct {
		ForeignBookID    string `json:"foreignBookId"`
		Title            string `json:"title"`
		Monitored        *bool  `json:"monitored"`
		QualityProfileID int64  `json:"qualityProfileId"`
		RootFolderPath   string `json:"rootFolderPath"`
		Author           *struct {
			QualityProfileID int64  `json:"qualityProfileId"`
			RootFolderPath   string `json:"rootFolderPath"`
		} `json:"author"`
		AddOptions *struct {
			SearchForNewBook bool `json:"searchForNewBook"`
		} `json:"addOptions"`
	}
	if !decode(w, r, &in) {
		return
	}
	bookID := strings.TrimSpace(in.ForeignBookID)
	if bookID == "" {
		refuse(w, failure{PropertyName: "ForeignBookId", ErrorMessage: "send foreignBookId", AttemptedValue: in.ForeignBookID})
		return
	}
	if !strings.Contains(bookID, ":") {
		bookID = mediafiles.BookIDKey + ":" + bookID
	}
	profID := in.QualityProfileID
	if profID == 0 && in.Author != nil {
		profID = in.Author.QualityProfileID
	}
	rootPath := strings.TrimSpace(in.RootFolderPath)
	if rootPath == "" && in.Author != nil {
		rootPath = strings.TrimSpace(in.Author.RootFolderPath)
	}
	var folderID int64
	if rootPath != "" {
		fs, err := database.Select[mediafiles.LibraryFolder](r.Context(), h.Store.Read(), "library_folders", "kind = 'book' AND stand_in = 0")
		if err != nil {
			internalError(w, err)
			return
		}
		for _, f := range fs {
			if strings.EqualFold(strings.TrimRight(f.Path, "/\\"), strings.TrimRight(rootPath, "/\\")) {
				folderID = f.ID
				break
			}
		}
	}
	format := mediafiles.BookEbook
	if profID > 0 {
		if rules, err := mediafiles.ReadarrPickRules(r.Context(), h.Store.Read()); err == nil {
			for _, p := range rules {
				if p.ID == profID && slices.Contains(p.Kinds, mediafiles.BookAudiobook) {
					format = mediafiles.BookAudiobook
					break
				}
			}
		}
	}
	keep := in.Monitored == nil || *in.Monitored
	opt := library.BookAddOptions{
		Forms:           []library.BookForm{{Format: format, PickRulesID: profID, LibraryFolderID: folderID, KeepUpToDate: &keep}},
		LibraryFolderID: folderID,
		KeepUpToDate:    &keep,
		WhyAdded:        "by_hand",
	}
	titleID, _, err := h.Library.AddBook(r.Context(), bookID, opt, actor(r))
	if err != nil {
		var already *library.BookAlreadyAddedError
		if errors.As(err, &already) {
			refuse(w, failure{PropertyName: "ForeignBookId", ErrorMessage: "this book is already in the Library", AttemptedValue: in.ForeignBookID, ErrorCode: "BookExistsValidator"})
			return
		}
		internalError(w, err)
		return
	}
	if in.AddOptions != nil && in.AddOptions.SearchForNewBook && h.Queue != nil {
		if slots, serr := mediafiles.ReadarrBookSlots(r.Context(), h.Store.Read(), []int64{titleID}, 0); serr == nil {
			for _, sl := range slots {
				_, _, _ = h.Queue.Enqueue(r.Context(), jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: sl.ID},
					map[string]any{"by_hand": true}, "hand_search_slot:"+itoa(sl.ID), actor(r))
			}
		}
	}
	rows, err := mediafiles.ReadarrBooks(r.Context(), h.Store.Read(), 0, titleID, "")
	if err != nil || len(rows) == 0 {
		internalError(w, err)
		return
	}
	w.Header().Set("Location", "/readarr/api/v1/book/"+itoa(titleID))
	writeJSON(w, http.StatusCreated, readarrBookOf(rows[0]))
}

func (h *handler) readarrPutBook(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID        int64 `json:"id"`
		Monitored *bool `json:"monitored"`
	}
	if !decode(w, r, &in) {
		return
	}
	id := in.ID
	if raw := r.PathValue("id"); raw != "" {
		var ok bool
		if id, ok = pathID(w, r); !ok {
			return
		}
	}
	if id <= 0 {
		notFound(w)
		return
	}
	if in.Monitored != nil {
		if err := mediafiles.ReadarrSetBookMonitored(r.Context(), h.Store, id, *in.Monitored, actor(r)); err != nil {
			internalError(w, err)
			return
		}
	}
	rows, err := mediafiles.ReadarrBooks(r.Context(), h.Store.Read(), 0, id, "")
	if err != nil {
		internalError(w, err)
		return
	}
	if len(rows) == 0 {
		notFound(w)
		return
	}
	writeJSON(w, http.StatusAccepted, readarrBookOf(rows[0]))
}

func (h *handler) readarrDeleteBook(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := h.title(r.Context(), id, "book"); err != nil {
		internalError(w, err)
		return
	}
	if h.Library == nil {
		message(w, http.StatusServiceUnavailable, "library is not available")
		return
	}
	delFiles := queryBool(r, "deleteFiles") && h.DeleteFiles != nil && h.DeleteFiles(r.Context())
	choice := library.RemoveChoice{DeleteFiles: delFiles, NeverAdd: queryBool(r, "addImportListExclusion")}
	if _, err := h.Library.Remove(r.Context(), id, choice, true, actor(r)); err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}
