package library

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/files"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// localSkip is a file that could not be saved this time; its reason is one
// of the skip codes.
type localSkip struct{ reason string }

func (e *localSkip) Error() string { return "not saved: " + e.reason }

// fingerprint is the sha256 of a file's bytes.
func fingerprint(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// fingerprintFile reads a regular file's fingerprint. A link or a folder by
// that name answers an error, so it is never read through or written.
func fingerprintFile(p string) (string, []byte, error) {
	fi, err := os.Lstat(p)
	if err != nil {
		return "", nil, err
	}
	if !fi.Mode().IsRegular() {
		return "", nil, errors.New("not a plain file")
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", nil, err
	}
	return fingerprint(b), b, nil
}

// legacyIDFile says the file at p is exactly the IDs-only file HolyArrs
// writes for this title today. Only then may it become a full details file:
// the mark alone proves nothing, as a person may edit the file and keep it.
func legacyIDFile(p string, t mediafiles.Title) bool {
	want := idFilesFor(t, IDFilesNFO)[filepath.Base(p)]
	_, b, err := fingerprintFile(p)
	return err == nil && want != nil && bytes.Equal(b, want)
}

func findLocal(recs []localRecord, t localTarget) *localRecord {
	for i := range recs {
		r := &recs[i]
		if r.VersionID == t.versionID && r.FileID == t.fileID && r.Kind == t.kind {
			return r
		}
	}
	return nil
}

// adoptLocal finds the row of a file saved beside an earlier video of the
// same name, which an upgrade replaced: the saved file stays HolyArrs' own.
func (s *Service) adoptLocal(ctx context.Context, recs []localRecord, t localTarget) *localRecord {
	for i := range recs {
		r := &recs[i]
		if r.VersionID != t.versionID || r.Kind != t.kind || r.FileID == t.fileID || r.FileID == 0 || r.State != "saved" ||
			!strings.HasPrefix(strings.ToLower(r.Name), strings.ToLower(t.base)) {
			continue
		}
		if fp, _, err := fingerprintFile(filepath.Join(t.dir, r.Name)); err != nil || fp != r.Fingerprint {
			continue
		}
		if s.Store.Write(ctx, func(tx *sql.Tx) error { return moveLocalToFile(ctx, tx, r.ID, t.fileID, s.now()) }) != nil {
			return nil
		}
		r.FileID = t.fileID
		return r
	}
	return nil
}

// decideLocal says what a run does with one target: nil work leaves it as
// it is, and kept says a file is already there.
func (s *Service) decideLocal(ctx context.Context, title mediafiles.Title, t localTarget, recs []localRecord, mode string) (*localWork, bool) {
	rec := findLocal(recs, t)
	if rec == nil && t.fileID > 0 {
		rec = s.adoptLocal(ctx, recs, t)
	}
	if rec != nil {
		p := filepath.Join(t.dir, rec.Name)
		switch rec.State {
		case "saved":
			fp, _, err := fingerprintFile(p)
			switch {
			case err == nil && fp == rec.Fingerprint && mode == LocalRefresh:
				return &localWork{t: t, rec: rec, action: "replace"}, false
			case err == nil && fp == rec.Fingerprint:
				return nil, true
			case err == nil || !errors.Is(err, fs.ErrNotExist):
				// Changed by someone, or swapped for a link: theirs now.
				s.markLocalChanged(ctx, *rec)
				return nil, true
			}
		case "changed":
			if _, err := os.Lstat(p); err == nil {
				return nil, true
			}
		}
	}
	present := presentLocal(t)
	if len(present) > 0 {
		own := filepath.Join(t.dir, t.base+t.ext)
		if mode == LocalMissing && t.isNFO() && len(present) == 1 && present[0] == own && legacyIDFile(own, title) {
			return &localWork{t: t, rec: rec, action: "replace"}, false
		}
		if rec != nil && rec.State == "skipped" {
			s.forgetLocalSkip(ctx, *rec)
		}
		return nil, true
	}
	if mode == LocalRefresh {
		return nil, false
	}
	return &localWork{t: t, rec: rec, action: "write"}, false
}

// clearLocalReason drops a failed refresh's reason once the saved file is
// found up to date.
func (s *Service) clearLocalReason(ctx context.Context, r localRecord) {
	r.Reason = ""
	if err := s.Store.Write(ctx, func(tx *sql.Tx) error { return putLocal(ctx, tx, r, s.now()) }); err != nil {
		log.Printf("library: saved file row: %v", err)
	}
}

// forgetLocalSkip drops a skip once someone else put a file in its place:
// the file is theirs, so HolyArrs neither retries nor claims it.
func (s *Service) forgetLocalSkip(ctx context.Context, r localRecord) {
	if err := s.Store.Write(ctx, func(tx *sql.Tx) error { return dropLocal(ctx, tx, r.ID) }); err != nil {
		log.Printf("library: saved file row: %v", err)
	}
}

func (s *Service) markLocalChanged(ctx context.Context, r localRecord) {
	r.State, r.Reason = "changed", ""
	if err := s.Store.Write(ctx, func(tx *sql.Tx) error { return putLocal(ctx, tx, r, s.now()) }); err != nil {
		log.Printf("library: saved file row: %v", err)
	}
}

// recordLocalSkip notes why a file was not saved, unless saving was turned
// off or the folder stopped asking for it meanwhile: then there is nothing
// to retry. A saved file whose refresh failed keeps its row, name and
// fingerprint, so it stays HolyArrs' own, and only gains the reason.
func (s *Service) recordLocalSkip(ctx context.Context, t mediafiles.Title, w localWork, reason string) {
	if !s.localStillWanted(ctx, w.t) {
		return
	}
	r := localRecord{TitleID: t.ID, VersionID: w.t.versionID, FileID: w.t.fileID, Kind: w.t.kind, Name: w.t.base + w.t.ext, State: "skipped", Reason: reason}
	if w.action == "replace" && w.rec != nil && w.rec.State == "saved" {
		r = *w.rec
		r.Reason = reason
	}
	if err := s.Store.Write(ctx, func(tx *sql.Tx) error { return putLocal(ctx, tx, r, s.now()) }); err != nil {
		log.Printf("library: saved file row: %v", err)
	}
}

// saveLocal makes one file's contents and writes it. done is false when
// the file was left as it is (it appeared meanwhile, or would not change).
func (s *Service) saveLocal(ctx context.Context, t mediafiles.Title, src *localSource, w localWork) (bool, error) {
	var body []byte
	ext := w.t.ext
	reason := ""
	if w.t.isNFO() {
		body, reason = src.nfo(ctx, w.t)
	} else {
		var u string
		if u, reason = src.picture(ctx, w.t); u != "" {
			// Looking the picture up may have taken a while: no download
			// once saving is off or the folder no longer asks for it.
			if !s.localStillWanted(ctx, w.t) {
				return false, nil
			}
			ext = pictureExt(u)
			var err error
			if body, err = s.readPicture(ctx, u); err != nil {
				log.Printf("library: picture for title %d: %v", t.ID, err)
				reason = skipPictureFail
			}
		}
	}
	if reason != "" {
		s.recordLocalSkip(ctx, t, w, reason)
		return false, &localSkip{reason}
	}
	// The fetch may have taken a while: saving may be off now, or this
	// folder may no longer ask for the file. Nothing is written then.
	// The file lock keeps this write apart from renames, moves and the ID
	// files, so no other writer can change the file between check and write.
	unlock := s.Store.LockFiles()
	defer unlock()
	if !s.localStillWanted(ctx, w.t) {
		return false, nil
	}
	name := w.t.base + ext
	dst := filepath.Join(w.t.dir, name)
	if !importer.InsideReal(w.t.root, w.t.dir) {
		s.recordLocalSkip(ctx, t, w, skipWriteFailed)
		return false, &localSkip{skipWriteFailed}
	}
	refresh := w.action == "replace" && w.rec != nil && w.rec.State == "saved"
	var old string
	switch {
	case refresh:
		old = filepath.Join(w.t.dir, w.rec.Name)
		fp, was, err := fingerprintFile(old)
		if err != nil || fp != w.rec.Fingerprint {
			s.markLocalChanged(ctx, *w.rec)
			return false, nil
		}
		if old == dst && bytes.Equal(was, body) {
			if w.rec.Reason != "" {
				s.clearLocalReason(ctx, *w.rec)
			}
			return false, nil
		}
		if old != dst {
			if _, err := os.Lstat(dst); err == nil {
				return false, nil // another file holds the new name
			}
		}
	case w.action == "replace":
		if !legacyIDFile(dst, t) {
			return false, nil
		}
	}
	var err error
	switch {
	case refresh && old == dst:
		// Checked again once the new copy is on disk, just before the swap,
		// so an edit made during the write is never replaced.
		err = replaceLocalFile(dst, body, func() bool {
			fp, _, err := fingerprintFile(dst)
			return err == nil && fp == w.rec.Fingerprint
		})
	case w.action == "replace" && !refresh:
		err = replaceLocalFile(dst, body, func() bool { return legacyIDFile(dst, t) })
	default:
		err = writeNewLocalFile(dst, body)
	}
	if errors.Is(err, fs.ErrExist) {
		return false, nil // someone put a file there meanwhile: it is theirs
	}
	if errors.Is(err, errLocalChanged) {
		if refresh {
			s.markLocalChanged(ctx, *w.rec)
		}
		return false, nil
	}
	if err != nil {
		log.Printf("library: saving %s: %v", dst, err)
		s.recordLocalSkip(ctx, t, w, skipWriteFailed)
		return false, &localSkip{skipWriteFailed}
	}
	if refresh && old != dst {
		_ = os.Remove(old)
	}
	r := localRecord{TitleID: t.ID, VersionID: w.t.versionID, FileID: w.t.fileID, Kind: w.t.kind, Name: name, State: "saved", Fingerprint: fingerprint(body)}
	if err := s.Store.Write(ctx, func(tx *sql.Tx) error { return putLocal(ctx, tx, r, s.now()) }); err != nil {
		return true, err
	}
	return true, nil
}

// localStillWanted asks again whether saving is on and the target's
// folder still asks for it.
func (s *Service) localStillWanted(ctx context.Context, t localTarget) bool {
	c, on := s.localFilesOn(ctx)
	if !on {
		return false
	}
	nfo, art := c.For(t.folder)
	if t.isNFO() {
		return nfo
	}
	return art[t.art]
}

// tempBeside is a hidden temporary name in dir.
func tempBeside(dir string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return filepath.Join(dir, ".holyarrs-"+hex.EncodeToString(b[:])+".tmp")
}

func writeTemp(dir string, body []byte) (string, error) {
	tmp := tempBeside(dir)
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return "", err
	}
	_, err = f.Write(body)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return tmp, nil
}

// writeNewLocalFile writes body to dst only when nothing is there: the
// whole file appears at once, and a file someone made meanwhile wins
// (fs.ErrExist). Disks without hard links get an exclusive create.
func writeNewLocalFile(dst string, body []byte) error {
	dir := filepath.Dir(dst)
	tmp, err := writeTemp(dir, body)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	if err := os.Link(tmp, dst); err == nil {
		return files.SyncDir(dir)
	} else if errors.Is(err, fs.ErrExist) {
		return err
	}
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return err
	}
	_, err = f.Write(body)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(dst)
		return err
	}
	return files.SyncDir(dir)
}

// errLocalChanged means the file changed while its new copy was written.
var errLocalChanged = errors.New("the file changed meanwhile")

// replaceLocalFile swaps the file at dst for body in one rename, so a
// reader never sees half of it. dst must be a plain file, and still must
// pass still once the new copy is synced, right before the swap.
func replaceLocalFile(dst string, body []byte, still func() bool) error {
	if fi, err := os.Lstat(dst); err != nil || !fi.Mode().IsRegular() {
		return errors.New("not a plain file")
	}
	dir := filepath.Dir(dst)
	tmp, err := writeTemp(dir, body)
	if err != nil {
		return err
	}
	if !still() {
		_ = os.Remove(tmp)
		return errLocalChanged
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return files.SyncDir(dir)
}

func pictureExt(u string) string {
	p, _, _ := strings.Cut(u, "?")
	switch ext := strings.ToLower(filepath.Ext(p)); ext {
	case ".png", ".webp":
		return ext
	}
	return ".jpg"
}

// readPicture fetches a picture through the artwork cache: one already
// kept is used as it is, and a new one is fetched from its allowed host.
func (s *Service) readPicture(ctx context.Context, u string) ([]byte, error) {
	if s.Artwork == nil {
		return nil, errors.New("no artwork cache")
	}
	name, err := s.Artwork.Fetch(ctx, u)
	if err != nil {
		return nil, err
	}
	p, ok := s.Artwork.Path(name)
	if !ok {
		return nil, errors.New("picture left the cache")
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxPicture+1))
}

// localSource reads what the files of one title hold, each part once and
// only when a file needs it.
type localSource struct {
	s     *Service
	title mediafiles.Title
	langs []string

	x       *metadata.ExportTitle
	xReason string
	xDone   bool

	seasons map[int]*metadata.ExportSeason
	failed  map[int]bool
}

func (src *localSource) exporter(ctx context.Context) (metadata.Exporter, bool) {
	if src.s.Exporter != nil {
		return src.s.Exporter, true
	}
	if src.s.Metadata == nil {
		return nil, false
	}
	return metadata.ExporterFor(ctx, src.s.Metadata)
}

func (src *localSource) tmdbID() string { return strings.TrimSpace(src.title.SourceIDs["tmdb"]) }

// titleData reads the title from the details source; reason says why not.
func (src *localSource) titleData(ctx context.Context) (*metadata.ExportTitle, string) {
	if src.xDone {
		return src.x, src.xReason
	}
	src.xDone = true
	if src.tmdbID() == "" {
		src.xReason = skipNoTMDB
		return nil, src.xReason
	}
	ex, ok := src.exporter(ctx)
	if !ok {
		src.xReason = skipNoDetails
		return nil, src.xReason
	}
	x, err := ex.ExportTitle(ctx, src.title.Kind, src.tmdbID(), src.langs)
	if err != nil {
		log.Printf("library: details for saved files of title %d: %v", src.title.ID, err)
		src.xReason = skipNoDetails
		return nil, src.xReason
	}
	src.x = &x
	return src.x, ""
}

func (src *localSource) season(ctx context.Context, n int) (*metadata.ExportSeason, string) {
	if src.seasons == nil {
		src.seasons, src.failed = map[int]*metadata.ExportSeason{}, map[int]bool{}
	}
	if se, ok := src.seasons[n]; ok {
		return se, ""
	}
	if src.failed[n] {
		return nil, skipNoDetails
	}
	if src.tmdbID() == "" {
		return nil, skipNoTMDB
	}
	ex, ok := src.exporter(ctx)
	if !ok {
		return nil, skipNoDetails
	}
	se, err := ex.ExportSeason(ctx, src.tmdbID(), n, src.langs)
	if err != nil {
		log.Printf("library: season %d for saved files of title %d: %v", n, src.title.ID, err)
		src.failed[n] = true
		return nil, skipNoDetails
	}
	src.seasons[n] = &se
	return &se, ""
}

// nfo is a details file's contents.
func (src *localSource) nfo(ctx context.Context, t localTarget) ([]byte, string) {
	x, reason := src.titleData(ctx)
	if x == nil {
		return nil, reason
	}
	langs := nfoLanguages(src.langs)
	switch {
	case src.title.Kind == "movie":
		return movieNFO(src.title, x, langs), ""
	case t.fileID == 0:
		return showNFO(src.title, x, nil, langs), ""
	}
	var parts []nfoEpisodePart
	for _, it := range t.items {
		p := nfoEpisodePart{Item: it}
		if it.Numbers.Season == nil || it.Numbers.Episode == nil {
			return nil, skipNoEpisode
		}
		se, reason := src.season(ctx, *it.Numbers.Season)
		if se == nil {
			return nil, reason
		}
		for i := range se.Episodes {
			if se.Episodes[i].Number == *it.Numbers.Episode {
				p.Source = &se.Episodes[i]
			}
		}
		parts = append(parts, p)
	}
	return episodeNFO(src.title, x, parts, langs), ""
}

// picture is the address of a target's picture. What the Library already
// keeps is used first; lettered artwork in another chosen language is read
// from the details source, as is anything the Library lacks.
func (src *localSource) picture(ctx context.Context, t localTarget) (string, string) {
	first := "en"
	if len(src.langs) > 0 {
		first = src.langs[0]
	}
	switch t.art {
	case ArtPoster:
		if first == "en" && src.title.PosterURL != "" {
			return src.title.PosterURL, ""
		}
		if x, _ := src.titleData(ctx); x != nil {
			if u := pickPicture(x.Images.Posters, src.langs, true, false); u != "" {
				return u, ""
			}
		}
		if src.title.PosterURL != "" {
			return src.title.PosterURL, ""
		}
	case ArtFanart:
		if src.title.Backdrop != "" {
			return src.title.Backdrop, ""
		}
		if x, _ := src.titleData(ctx); x != nil {
			if u := pickPicture(x.Images.Backdrops, src.langs, false, false); u != "" {
				return u, ""
			}
		}
	case ArtClearLogo:
		local := strings.HasSuffix(strings.ToLower(src.title.Logo), ".png")
		if first == "en" && local {
			return src.title.Logo, ""
		}
		if x, _ := src.titleData(ctx); x != nil {
			if u := pickPicture(x.Images.Logos, src.langs, true, true); u != "" {
				return u, ""
			}
		}
		if local {
			return src.title.Logo, ""
		}
	case ArtBanner:
		if src.s.Banner == nil || src.tmdbID() == "" {
			return "", skipNoBanner
		}
		u, err := src.s.Banner(ctx, src.title.Kind, src.tmdbID())
		if err != nil {
			return "", skipNoPicture
		}
		if u != "" {
			return u, ""
		}
	case ArtSeasonPoster:
		se, reason := src.season(ctx, t.season)
		if se == nil {
			return "", reason
		}
		if u := pickPicture(se.Posters, src.langs, true, false); u != "" {
			return u, ""
		}
	case ArtEpisodeThumb:
		for _, it := range t.items {
			if it.Still != "" {
				return it.Still, ""
			}
		}
		if len(t.items) > 0 && t.items[0].Numbers.Season != nil && t.items[0].Numbers.Episode != nil {
			se, reason := src.season(ctx, *t.items[0].Numbers.Season)
			if se == nil {
				return "", reason
			}
			for _, e := range se.Episodes {
				if e.Number == *t.items[0].Numbers.Episode && e.Still != "" {
					return e.Still, ""
				}
			}
		}
	}
	return "", skipNoPicture
}

// pickPicture chooses from a picture list. Lettered artwork takes each
// chosen language in turn, then a picture without text, then English;
// textless artwork takes a picture without text first. Within a step the
// picture in the language's own region wins, then the highest vote.
func pickPicture(list []metadata.CardImage, langs []string, lettered, pngOnly bool) string {
	order := append([]string{}, langs...)
	if lettered {
		order = append(order, "", "en")
	} else {
		order = append([]string{""}, append(order, "en")...)
	}
	for _, want := range order {
		pick, rank, vote := "", 0, -1.0
		for _, x := range list {
			if pngOnly && !strings.HasSuffix(strings.ToLower(x.Path), ".png") {
				continue
			}
			r := 0
			if want == "" {
				if x.Lang == nil || *x.Lang == "" {
					r = 1
				}
			} else {
				r = metadata.LangScore(want, x.Lang, x.Country)
			}
			if r > 0 && (r > rank || r == rank && x.Vote > vote) {
				pick, rank, vote = x.Path, r, x.Vote
			}
		}
		if pick != "" {
			return pick
		}
	}
	return ""
}
