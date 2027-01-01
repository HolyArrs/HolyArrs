package library

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strings"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// partBack says a part of an audiobook is on disk again. The others can have
// been numbered without it.
func (c *copyOnDisk) partBack() bool {
	return c.BookFormat == mediafiles.BookAudiobook && slices.ContainsFunc(c.back, func(f mediafiles.File) bool { return f.Role == "main" })
}

// holds says folder is the copy's own or in it.
func (c *copyOnDisk) holds(folder string) bool {
	return strings.EqualFold(folder, c.FolderName) || underFolder(folder, c.FolderName)
}

// sameRecording tells which copies of a book can take f in place of files that
// are all gone: one without an edition, and one whose edition f surely is, or a
// reissue of it. Another reader's recording is for a person to bring in.
func (r *bookRescan) sameRecording(ctx context.Context, titleID int64, f formOnDisk) (func(c *copyOnDisk) bool, error) {
	copies, err := mediafiles.BookCopies(ctx, r.s.Store.Read(), titleID)
	if err != nil {
		return nil, err
	}
	editions, err := r.editions(ctx, titleID)
	if err != nil {
		return nil, err
	}
	pick := cluesOfForm(f.read).pickEdition(editions, f.format, f.lengthMS())
	is := slices.IndexFunc(editions, func(e metadata.BookEdition) bool { return pick.why == "" && e.ID == pick.id })
	return func(c *copyOnDisk) bool {
		at := slices.IndexFunc(copies, func(x mediafiles.BookCopy) bool { return x.ID == c.ID })
		if at < 0 || copies[at].SourceID == "" {
			return at >= 0
		}
		has := slices.IndexFunc(editions, func(e metadata.BookEdition) bool { return bookSourceID(e.ID) == copies[at].SourceID })
		return is >= 0 && has >= 0 && (is == has || f.format == mediafiles.BookAudiobook && sameReaders(editions[is], editions[has]))
	}, nil
}

// update brings one copy up to date with its files on disk.
func (r *bookRescan) update(ctx context.Context, d bookOnDisk, f formOnDisk, versionID int64, owners map[string]mediafiles.BookFileOwner, unknown bool) error {
	at := slices.IndexFunc(r.copies, func(c *copyOnDisk) bool { return c.ID == versionID })
	if at < 0 {
		return nil
	}
	c := r.copies[at]
	again := len(c.changed) > 0 || c.renamed || c.partBack()
	if c.BookFormat != f.format || !unknown && !again && len(d.companions(r.s.now())) == 0 {
		return nil
	}
	db := r.s.Store.Read()
	copies, err := mediafiles.BookCopies(ctx, db, c.TitleID)
	if err != nil {
		return err
	}
	have := slices.IndexFunc(copies, func(x mediafiles.BookCopy) bool { return x.ID == versionID })
	if have < 0 {
		return nil
	}
	known, err := mediafiles.VersionRescanFiles(ctx, db, versionID)
	if err != nil {
		return err
	}
	rows, replaced := fitParts(d.placed(f, "", r.s.now()).files, known, f.doubts)
	news := 0
	var first string
	for _, f := range rows {
		if f.State == "present" && owners[f.RelativePath].FileID == 0 {
			news, first = news+1, cmp.Or(first, f.RelativePath)
		}
	}
	if len(rows) == 0 || news == 0 && !again {
		return nil
	}
	if err := r.s.Store.Write(ctx, func(tx *sql.Tx) error {
		if err := mediafiles.FillBookTx(ctx, tx, copies[have], rows, "files found by a rescan", r.s.now(), r.by); err != nil || len(replaced) == 0 {
			return err
		}
		return mediafiles.DropMissingBookFilesTx(ctx, tx, c.ID, replaced)
	}); err != nil {
		return err
	}
	if r.res.Found += news; news > 0 {
		r.emit(ctx, c, domain.EventAdopted, countFiles(news)+" added on disk ("+first+")", first)
	}
	return nil
}

// fitParts fits what was read of a copy to the files known of it. It gives the
// files to store, with their place among the parts, and the ids of the missing
// ones they take the place of. Parts that stay missing come after those on
// disk, with the place they have now.
//
// When the reading holds something else too, or its order is not certain, only
// the known files are taken, each with the place it had: a new file must not
// turn a known order into a guess.
func fitParts(rows, known []mediafiles.File, doubts []importer.BookDoubt) (out []mediafiles.File, replaced []int64) {
	was := map[string]mediafiles.File{}
	for _, f := range known {
		was[f.RelativePath] = f
	}
	keep, gap := false, false
	for _, x := range doubts {
		switch x.Kind {
		case importer.BookSeveral, importer.BookAlbumsDiffer, importer.BookNarratorsDiffer, importer.BookOrderUnsure, importer.BookOrderDiffers:
			keep = true
		case importer.BookPartMissing, importer.BookPartRefused:
			gap = true
		}
	}
	if keep {
		for _, f := range rows {
			old, ok := was[f.RelativePath]
			if !ok {
				continue
			}
			for _, k := range []string{mediafiles.BookPartKey, mediafiles.BookDoubtsKey} {
				if delete(f.MediaInfo, k); old.MediaInfo[k] != nil {
					f.MediaInfo[k] = old.MediaInfo[k]
				}
			}
			out = append(out, f)
		}
		return out, nil
	}

	var gone []mediafiles.File
	for _, f := range known {
		if f.State == "missing" && f.Role == "main" && !slices.ContainsFunc(rows, func(x mediafiles.File) bool { return x.RelativePath == f.RelativePath }) {
			gone = append(gone, f)
		}
	}
	slices.SortStableFunc(gone, func(a, b mediafiles.File) int { return a.BookPart() - b.BookPart() })
	taken := func(f mediafiles.File) bool { return slices.Contains(replaced, f.ID) }
	take := func(n int, fits func(f mediafiles.File) bool) {
		for _, f := range gone {
			if n > 0 && !taken(f) && fits(f) {
				replaced = append(replaced, f.ID)
				n--
			}
		}
	}
	old := func(f mediafiles.File) bool { x, ok := was[f.RelativePath]; return ok && x.Role == "main" }
	switch {
	case !slices.ContainsFunc(rows, old):
		take(len(gone), func(mediafiles.File) bool { return true }) // another copy, whole
	case gap:
	default:
		// New files take the place of the missing ones between the same known
		// parts, and of an ebook's of the same type.
		after, news := 0, 0
		for _, f := range rows {
			switch {
			case f.Role != "main":
			case f.BookPart() == 0:
				if !old(f) {
					take(1, func(m mediafiles.File) bool { return m.BookType() == f.BookType() })
				}
			case old(f):
				before := was[f.RelativePath].BookPart()
				take(news, func(m mediafiles.File) bool { return m.BookPart() > after && m.BookPart() < before })
				after, news = before, 0
			default:
				news++
			}
		}
		take(news, func(m mediafiles.File) bool { return m.BookPart() > after })
	}

	// A part that is still missing keeps its place between the others. What was
	// unsure when it was read is said by those on disk now.
	var parts []mediafiles.File
	for _, f := range rows {
		if f.BookPart() > 0 {
			parts = append(parts, f)
		}
	}
	at := 0
	for _, m := range gone {
		if m.BookPart() == 0 || taken(m) {
			continue
		}
		at = max(at, placeOfMissing(m, parts, was))
		parts = slices.Insert(parts, at, m)
		at++
		delete(m.MediaInfo, mediafiles.BookDoubtsKey)
		rows = append(rows, m)
	}
	for i, f := range parts {
		f.MediaInfo[mediafiles.BookPartKey] = i + 1
	}
	return rows, replaced
}

// placeOfMissing is where in parts the missing part m belongs: between the known
// ones it was between, and among new ones there by its name.
func placeOfMissing(m mediafiles.File, parts []mediafiles.File, was map[string]mediafiles.File) int {
	from := 0
	for i, f := range parts {
		if n := was[f.RelativePath].BookPart(); n > m.BookPart() {
			break
		} else if n > 0 {
			from = i + 1
		}
	}
	for i, f := range parts[from:] {
		if was[f.RelativePath].BookPart() > 0 || importer.NaturalOrder(m.RelativePath, f.RelativePath) < 0 {
			return from + i
		}
	}
	return len(parts)
}

// editions are the editions saved of a book, as the metadata server gave them.
func (r *bookRescan) editions(ctx context.Context, titleID int64) ([]metadata.BookEdition, error) {
	saved, err := mediafiles.BookEditions(ctx, r.s.Store.Read(), titleID)
	if err != nil {
		return nil, err
	}
	var editions []metadata.BookEdition
	for _, e := range saved {
		if e.SourceID == nil || e.DroppedAt != nil {
			continue
		}
		x := metadata.BookEdition{ID: strings.TrimPrefix(*e.SourceID, bookSourceID("")), Format: e.Format, Title: e.Name, Language: e.Language, ISBNs: e.ISBNs, ASINs: e.ASINs,
			Narrators: e.Narrators, Abridged: e.Abridged, Production: e.Production}
		if e.LengthMS != nil {
			x.LengthMS = *e.LengthMS
		}
		editions = append(editions, x)
	}
	return editions, nil
}
