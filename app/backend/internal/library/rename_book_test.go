package library

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/books/bookfiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

func sha256Of(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestRenameBooksSingleAndMultipart(t *testing.T) {
	r := books(t)
	b := saltLantern()
	b.Editions[2].LengthMS, b.Editions[3].LengthMS = 10_000, 9_000_000
	r.shelf["bk-lantern"], r.shelf["bk-observatory"] = b, observatory()
	r.put("both-forms", "eighty-parts")
	const dir, deep = "Mara Ellwood/The Salt Lantern", "Mara Ellwood/The Tidewater Lamps/2 - The Drowned Observatory"

	// Put cover.jpg alongside both books so rename must carry companion files.
	saltCover := filepath.Join(r.root, filepath.FromSlash(dir), "cover.jpg")
	obsCover := filepath.Join(r.root, filepath.FromSlash(deep), "cover.jpg")
	if err := os.WriteFile(saltCover, []byte("salt-cover-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(obsCover, []byte("obs-cover-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	epubHash := sha256Of(t, filepath.Join(r.root, filepath.FromSlash(dir), "The Salt Lantern.epub"))
	mobiHash := sha256Of(t, filepath.Join(r.root, filepath.FromSlash(dir), "The Salt Lantern.mobi"))
	m4bHash := sha256Of(t, filepath.Join(r.root, filepath.FromSlash(dir), "The Salt Lantern.m4b"))
	saltCoverHash := sha256Of(t, saltCover)
	obsCoverHash := sha256Of(t, obsCover)
	partHashes := make([]string, 80)
	for i := 1; i <= 80; i++ {
		partHashes[i-1] = sha256Of(t, filepath.Join(r.root, filepath.FromSlash(deep), fmt.Sprintf("The Drowned Observatory - %d.mp3", i)))
	}

	p := r.scan()
	got := r.adopt(AdoptChoice{Folder: dir, ID: p.Folders[0].Match.ID}, AdoptChoice{Folder: deep, ID: p.Folders[1].Match.ID})
	if len(got) != 2 || got[0].Error != "" || got[1].Error != "" {
		t.Fatalf("adopt = %+v", got)
	}
	saltID, obsID := got[0].TitleID, got[1].TitleID

	// Change book naming patterns: author_sort, series folder, custom book folder and part format.
	ns := mediafiles.NamingDefaults()
	ns.BookAuthorFolderPattern = "{author_sort}"
	ns.BookSeriesFolders = true
	ns.BookSeriesFolderPattern = "{bookseries}"
	ns.BookFolderPattern = "{bookseries_number} - {book_title} ({year})"
	ns.BookFilePattern = "{book_title} - {author}"
	ns.BookPartPattern = "{part} - {book_title}"
	if err := mediafiles.PutNamingSettings(r.ctx, r.Store, ns, domain.System); err != nil {
		t.Fatalf("PutNamingSettings: %v", err)
	}

	// Preview and apply to one book (The Salt Lantern: epub + mobi + m4b sharing one folder).
	steps, err := PlanRename(r.ctx, r.Store.Read(), []int64{saltID})
	if err != nil {
		t.Fatalf("PlanRename one book: %v", err)
	}
	if len(steps) != 3 {
		t.Fatalf("expected 3 steps (epub, mobi, m4b), got %d: %+v", len(steps), steps)
	}
	const wantSaltDir = "Ellwood, Mara/The Tidewater Lamps/1 - The Salt Lantern (2026)"
	wantSalt := map[string]bool{
		wantSaltDir + "/The Salt Lantern - Mara Ellwood.epub": true,
		wantSaltDir + "/The Salt Lantern - Mara Ellwood.mobi": true,
		wantSaltDir + "/The Salt Lantern - Mara Ellwood.m4b":  true,
	}
	for _, s := range steps {
		if s.Skip != "" || !wantSalt[s.To] {
			t.Fatalf("unexpected step for Salt Lantern: %+v", s)
		}
	}
	n, err := r.ApplyRename(r.ctx, steps, 0, domain.System)
	if err != nil || n != 3 {
		t.Fatalf("ApplyRename Salt Lantern: n=%d err=%v", n, err)
	}
	if sha256Of(t, filepath.Join(r.root, filepath.FromSlash(wantSaltDir), "The Salt Lantern - Mara Ellwood.epub")) != epubHash {
		t.Fatal("epub sha256 changed")
	}
	if sha256Of(t, filepath.Join(r.root, filepath.FromSlash(wantSaltDir), "The Salt Lantern - Mara Ellwood.mobi")) != mobiHash {
		t.Fatal("mobi sha256 changed")
	}
	if sha256Of(t, filepath.Join(r.root, filepath.FromSlash(wantSaltDir), "The Salt Lantern - Mara Ellwood.m4b")) != m4bHash {
		t.Fatal("m4b sha256 changed")
	}
	if sha256Of(t, filepath.Join(r.root, filepath.FromSlash(wantSaltDir), "cover.jpg")) != saltCoverHash {
		t.Fatal("Salt Lantern cover.jpg did not follow")
	}

	// Preview and apply to the whole Library: 80 parts numbered 01 to 80.
	allSteps, err := PlanRename(r.ctx, r.Store.Read(), nil)
	if err != nil {
		t.Fatalf("PlanRename library: %v", err)
	}
	if len(allSteps) != 80 {
		t.Fatalf("expected 80 steps for Drowned Observatory, got %d", len(allSteps))
	}
	const wantObsDir = "Ellwood, Mara/The Tidewater Lamps/2 - The Drowned Observatory (2018)"
	for i, s := range allSteps {
		want := fmt.Sprintf("%s/%02d - The Drowned Observatory.mp3", wantObsDir, i+1)
		if s.Skip != "" || s.To != want {
			t.Fatalf("part %d step = %+v, want %q", i+1, s, want)
		}
	}
	n, err = r.ApplyRename(r.ctx, allSteps, 0, domain.System)
	if err != nil || n != 80 {
		t.Fatalf("ApplyRename 80 parts: n=%d err=%v", n, err)
	}
	for i := 1; i <= 80; i++ {
		f := filepath.Join(r.root, filepath.FromSlash(wantObsDir), fmt.Sprintf("%02d - The Drowned Observatory.mp3", i))
		if sha256Of(t, f) != partHashes[i-1] {
			t.Fatalf("part %d sha256 changed", i)
		}
	}
	if sha256Of(t, filepath.Join(r.root, filepath.FromSlash(wantObsDir), "cover.jpg")) != obsCoverHash {
		t.Fatal("Observatory cover.jpg did not follow")
	}
	if _, err := os.Stat(filepath.Join(r.root, "Mara Ellwood")); !os.IsNotExist(err) {
		t.Fatalf("old emptied Mara Ellwood folder still exists: %v", err)
	}

	// Second preview is empty, and rescanning keeps all 80 parts without doubling.
	if again, err := PlanRename(r.ctx, r.Store.Read(), nil); err != nil || len(again) != 0 {
		t.Fatalf("second PlanRename = %d err=%v", len(again), err)
	}
	if _, err := r.RescanTitle(r.ctx, obsID, domain.System); err != nil {
		t.Fatalf("RescanTitle after rename: %v", err)
	}
	copies, err := mediafiles.BookCopies(r.ctx, r.Store.Read(), obsID)
	if err != nil || len(copies) != 1 || copies[0].Files != 80 {
		t.Fatalf("after rescan: copies=%+v err=%v", copies, err)
	}

	// Switch off: PlanRename hides books even when patterns change again.
	ns.BookFilePattern = "{author} - {book_title} ({year})"
	if err := mediafiles.PutNamingSettings(r.ctx, r.Store, ns, domain.System); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOLYARRS_FLAGS", "")
	if hidden, err := PlanRename(r.ctx, r.Store.Read(), nil); err != nil || len(hidden) != 0 {
		t.Fatalf("books leaked in PlanRename while switch is off: %d err=%v", len(hidden), err)
	}
}

func TestRenameBookUnsafeAndNonLatinNames(t *testing.T) {
	r := books(t)
	odd := metadata.Book{
		ID: "bk-odd", Title: "Night / Dawn: Why? 夜明け الكتاب", Language: "en", FirstPublished: "2024-01-01",
		Authors: []metadata.BookAuthorName{{ID: "au-odd", Name: "Sora / الحارثي"}},
		Editions: []metadata.BookEdition{
			{ID: "ed-odd-e", Format: "ebook", Title: "Night / Dawn: Why? 夜明け الكتاب", Language: "en", Published: "2024-01-01"},
		},
	}
	r.shelf["bk-odd"] = odd
	rawDir := filepath.Join(r.root, "Incoming", "Odd")
	if err := os.MkdirAll(rawDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := bookfiles.Write(rawDir, []bookfiles.File{{Path: "odd.epub", Data: bookfiles.Make("epub", bookfiles.Book{Title: odd.Title, Authors: []string{odd.Authors[0].Name}})}}); err != nil {
		t.Fatal(err)
	}
	r.settle(r.clock.Add(-24 * time.Hour))
	got := r.adopt(AdoptChoice{Folder: "Incoming/Odd", ID: "holyarrs:bk-odd"})
	if len(got) != 1 || got[0].Error != "" {
		t.Fatalf("adopt = %+v", got)
	}
	steps, err := PlanRename(r.ctx, r.Store.Read(), []int64{got[0].TitleID})
	if err != nil || len(steps) != 1 || steps[0].Skip != "" {
		t.Fatalf("PlanRename = %+v err=%v", steps, err)
	}
	if strings.ContainsAny(steps[0].To, `:*?"<>|\`) {
		t.Fatalf("unsafe characters in target %q", steps[0].To)
	}
	if n, err := r.ApplyRename(r.ctx, steps, 0, domain.System); err != nil || n != 1 {
		t.Fatalf("ApplyRename: n=%d err=%v", n, err)
	}
	if _, err := r.RescanTitle(r.ctx, got[0].TitleID, domain.System); err != nil {
		t.Fatalf("RescanTitle: %v", err)
	}
	copies, err := mediafiles.BookCopies(r.ctx, r.Store.Read(), got[0].TitleID)
	if err != nil || len(copies) != 1 || copies[0].Files != 1 {
		t.Fatalf("copies after rescan = %+v err=%v", copies, err)
	}
}
