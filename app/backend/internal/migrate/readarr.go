package migrate

import (
	"path"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// readarrBookForm detects whether a Readarr book/profile is an ebook or an audiobook.
func readarrProfileForm(p Profile) string {
	all := strings.ToLower(p.Name + " " + p.Cutoff + " " + strings.Join(p.Allowed, " ") + " " + strings.Join(p.Qualities, " "))
	audio := strings.Contains(all, "m4b") || strings.Contains(all, "mp3") || strings.Contains(all, "flac") ||
		strings.Contains(all, "audiobook") || strings.Contains(all, "audio") || strings.Contains(all, "aac") || strings.Contains(all, "opus")
	ebook := strings.Contains(all, "epub") || strings.Contains(all, "azw") || strings.Contains(all, "mobi") ||
		strings.Contains(all, "pdf") || strings.Contains(all, "ebook")
	if audio && !ebook {
		return mediafiles.BookAudiobook
	}
	if audio && strings.Contains(strings.ToLower(p.Name+" "+p.Cutoff), "audio") {
		return mediafiles.BookAudiobook
	}
	return mediafiles.BookEbook
}

func bookFormFromExt(p string) string {
	switch strings.ToLower(path.Ext(strings.ReplaceAll(p, `\`, "/"))) {
	case ".m4b", ".mp3", ".m4a", ".flac", ".ogg", ".opus", ".aac", ".wma", ".wav":
		return mediafiles.BookAudiobook
	case ".epub", ".pdf", ".mobi", ".azw3", ".azw", ".kf8":
		return mediafiles.BookEbook
	}
	return ""
}

func bookFormFromEdition(ed map[string]any) string {
	fmtName := strings.ToLower(str(ed["format"]))
	if strings.Contains(fmtName, "audio") || strings.Contains(fmtName, "audible") || strings.Contains(fmtName, "mp3") || strings.Contains(fmtName, "m4b") {
		return mediafiles.BookAudiobook
	}
	if v, ok := ed["isebook"]; ok && v != nil && boolean(v) {
		return mediafiles.BookEbook
	}
	if strings.Contains(fmtName, "ebook") || strings.Contains(fmtName, "kindle") || strings.Contains(fmtName, "epub") || strings.Contains(fmtName, "pdf") {
		return mediafiles.BookEbook
	}
	return ""
}

func cleanISBN(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(raw)) {
		if (r >= '0' && r <= '9') || r == 'X' {
			b.WriteRune(r)
		}
	}
	s := b.String()
	if len(s) == 10 || len(s) == 13 {
		return s
	}
	return ""
}

func yearFromDate(raw string) int {
	raw = strings.TrimSpace(raw)
	if len(raw) < 4 {
		return 0
	}
	n := num(raw[:4])
	if n < 1000 || n > 2200 {
		return 0
	}
	return int(n)
}

// buildReadarr populates s.BookAuthors, s.Titles and s.Exclusions from Readarr v1 rows.
func (r arrReader) buildReadarr(s *Snapshot, in *arrRows, profileName map[int64]string, labels func(any) []string) {
	profByID := map[int64]Profile{}
	serverForms := map[string]bool{}
	for _, p := range s.QualityProfiles {
		profByID[p.ID] = p
		serverForms[readarrProfileForm(p)] = true
	}

	// Authors come in sets["titles"] (from /author or Authors joined with AuthorMetadata).
	type authorRec struct {
		id, metaID  int64
		name        string
		foreignID   string
		path, root  string
		monitored   bool
		profileID   int64
		profileName string
		forms       map[string]bool
	}
	authorsByID := map[int64]*authorRec{}
	authorsByMeta := map[int64]*authorRec{}
	var authorList []*authorRec
	for _, m := range in.sets["titles"] {
		a := &authorRec{
			id:          num(m["id"]),
			metaID:      num(m["authormetadataid"]),
			name:        clip(str(first(m, "authorname", "name")), maxName),
			foreignID:   clip(str(m["foreignauthorid"]), 60),
			path:        str(m["path"]),
			root:        str(m["rootfolderpath"]),
			monitored:   boolean(m["monitored"]),
			profileID:   num(first(m, "qualityprofileid", "profileid")),
			forms:       map[string]bool{},
		}
		a.profileName = profileName[a.profileID]
		if a.root == "" {
			a.root = folderOf(a.path, s.Folders)
		}
		if p, ok := profByID[a.profileID]; ok {
			a.forms[readarrProfileForm(p)] = true
		}
		authorsByID[a.id] = a
		if a.metaID != 0 {
			authorsByMeta[a.metaID] = a
		}
		authorList = append(authorList, a)
	}

	// Index backup editions by bookId and editionId -> bookId (Readarr's
	// BookFiles SQLite table carries EditionId rather than BookId).
	edsByBook := map[int64][]map[string]any{}
	edToBook := map[int64]int64{}
	for _, ed := range in.sets["editions"] {
		bid := num(ed["bookid"])
		if bid != 0 {
			edsByBook[bid] = append(edsByBook[bid], ed)
			if eid := num(ed["id"]); eid != 0 {
				edToBook[eid] = bid
			}
		}
	}

	// Index book files by bookId (falling back to EditionId -> BookId for backups).
	filesByBook := map[int64][]string{}
	for _, bf := range in.sets["bookfiles"] {
		bid := num(bf["bookid"])
		if bid == 0 {
			bid = edToBook[num(bf["editionid"])]
		}
		if bid == 0 {
			continue
		}
		if p := str(bf["path"]); p != "" {
			filesByBook[bid] = append(filesByBook[bid], p)
		}
	}

	for _, bm := range in.sets["books"] {
		bid := num(bm["id"])
		title := clip(str(bm["title"]), maxName)
		if title == "" {
			continue
		}
		a := authorsByID[num(bm["authorid"])]
		if a == nil {
			a = authorsByMeta[num(bm["authormetadataid"])]
		}
		authorName, authorPath, rootPath := "", "", ""
		var profileID int64
		var profName string
		if a != nil {
			authorName, authorPath, rootPath, profileID, profName = a.name, a.path, a.root, a.profileID, a.profileName
		}
		if am := obj(bm["author"]); am != nil {
			am = lower(am)
			if authorName == "" {
				authorName = clip(str(first(am, "authorname", "name")), maxName)
			}
			if authorPath == "" {
				authorPath = str(am["path"])
			}
			if rootPath == "" {
				rootPath = str(am["rootfolderpath"])
			}
		}

		// Collect editions (API embeds editions on the book; backup keeps them in Editions table).
		var eds []map[string]any
		for _, raw := range list(bm["editions"]) {
			if em := obj(raw); em != nil {
				eds = append(eds, lower(em))
			}
		}
		if len(eds) == 0 {
			eds = edsByBook[bid]
		}

		ids := map[string]string{}
		if v := clip(str(bm["holyarrsid"]), 60); v != "" {
			ids["holyarrs"] = v
		}
		if v := clip(str(bm["openlibraryid"]), 60); v != "" {
			ids["openlibrary"] = v
		}
		if v := clip(str(bm["foreignbookid"]), 60); v != "" {
			if strings.HasPrefix(strings.ToLower(v), "ol") {
				ids["openlibrary"] = v
			} else if isDigits(v) {
				ids["goodreads"] = v
			} else if strings.HasPrefix(strings.ToLower(v), "bk-") {
				ids["holyarrs"] = v
			} else {
				ids["goodreads"] = v
			}
		}
		edForm := ""
		for _, em := range eds {
			mon := boolean(em["monitored"])
			if isbn := cleanISBN(str(first(em, "isbn13", "isbn10", "isbn"))); isbn != "" && (mon || ids["isbn"] == "") {
				ids["isbn"] = isbn
			}
			if asin := clip(strings.ToUpper(str(em["asin"])), 20); asin != "" && (mon || ids["asin"] == "") {
				ids["asin"] = asin
			}
			if f := bookFormFromEdition(em); f != "" && (mon || edForm == "") {
				edForm = f
			}
		}
		if isbn := cleanISBN(str(first(bm, "isbn13", "isbn"))); isbn != "" && ids["isbn"] == "" {
			ids["isbn"] = isbn
		}
		if asin := clip(strings.ToUpper(str(bm["asin"])), 20); asin != "" && ids["asin"] == "" {
			ids["asin"] = asin
		}

		files := filesByBook[bid]
		form := ""
		for _, fp := range files {
			if f := bookFormFromExt(fp); f != "" {
				form = f
				break
			}
		}
		if form == "" {
			form = edForm
		}
		if form == "" {
			if p, ok := profByID[profileID]; ok {
				form = readarrProfileForm(p)
			} else if serverForms[mediafiles.BookAudiobook] && !serverForms[mediafiles.BookEbook] {
				form = mediafiles.BookAudiobook
			} else {
				form = mediafiles.BookEbook
			}
		}
		if a != nil {
			a.forms[form] = true
		}

		bookPath := ""
		if len(files) > 0 {
			bookPath = path.Dir(strings.ReplaceAll(files[0], `\`, "/"))
		} else if p := str(bm["path"]); p != "" {
			bookPath = p
		} else if authorPath != "" {
			bookPath = path.Join(strings.ReplaceAll(authorPath, `\`, "/"), title)
		}
		if rootPath == "" {
			rootPath = folderOf(bookPath, s.Folders)
		}
		mon := boolean(bm["monitored"])
		copySnap := BookCopySnap{
			Form:      form,
			Path:      bookPath,
			Folder:    rootPath,
			Monitored: mon,
			Profile:   profName,
			ProfileID: profileID,
			Files:     files,
		}
		t := Title{
			SourceID:   bid,
			Kind:       "book",
			Name:       title,
			Author:     authorName,
			Year:       yearFromDate(str(bm["releasedate"])),
			IDs:        ids,
			Path:       bookPath,
			Folder:     rootPath,
			Monitored:  mon,
			Profile:    profName,
			ProfileID:  profileID,
			Added:      str(bm["added"]),
			Tags:       labels(bm["tags"]),
			BookCopies: []BookCopySnap{copySnap},
		}
		if len(t.IDs) == 0 {
			t.IDs = nil
		}
		s.Titles = append(s.Titles, t)
	}

	for _, a := range authorList {
		if a.name == "" {
			continue
		}
		var forms []string
		for f := range a.forms {
			forms = append(forms, f)
		}
		if len(forms) == 0 {
			if serverForms[mediafiles.BookAudiobook] && !serverForms[mediafiles.BookEbook] {
				forms = []string{mediafiles.BookAudiobook}
			} else {
				forms = []string{mediafiles.BookEbook}
			}
		}
		slices.Sort(forms)
		aIDs := map[string]string{}
		if a.foreignID != "" {
			if strings.HasPrefix(strings.ToLower(a.foreignID), "au-") {
				aIDs["holyarrs"] = a.foreignID
			} else if strings.HasPrefix(strings.ToLower(a.foreignID), "ol") {
				aIDs["openlibrary"] = a.foreignID
			} else {
				aIDs["goodreads"] = a.foreignID
			}
		}
		ba := BookAuthor{Name: a.name, Monitored: a.monitored, Forms: forms}
		if len(aIDs) > 0 {
			ba.IDs = aIDs
			if h := aIDs["holyarrs"]; h != "" {
				ba.SourceID = h
			}
		}
		s.BookAuthors = append(s.BookAuthors, ba)
	}

	for _, m := range in.sets["exclusions"] {
		e := Exclusion{IDs: map[string]string{}, Name: str(first(m, "booktitle", "authorname", "title", "name"))}
		if v := clip(str(m["foreignid"]), 60); v != "" && v != "0" {
			if strings.HasPrefix(strings.ToLower(v), "bk-") {
				e.IDs["holyarrs"] = v
			} else if strings.HasPrefix(strings.ToLower(v), "ol") {
				e.IDs["openlibrary"] = v
			} else {
				e.IDs["goodreads"] = v
			}
		}
		s.Exclusions = append(s.Exclusions, e)
	}
}
