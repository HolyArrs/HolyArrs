package migrate

import (
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// matchBookPreset picks the ready-made Pick rules preset for a Readarr or
// LazyLibrarian quality profile.
func matchBookPreset(p Profile, scores string) (string, string) {
	if readarrProfileForm(p) == mediafiles.BookAudiobook {
		return "Audiobook (standard)", "it wants audiobook formats (" + clip(p.Cutoff, 60) + ")" + scores
	}
	return "Ebook (EPUB first)", "it wants ebook formats (" + clip(p.Cutoff, 60) + ")" + scores
}

// placeBook maps an old book folder path onto a planned book Library folder.
// Unlike movies and shows, books commonly live in nested Author/Title or
// Author/Series/Title folders inside their Library folder.
func (b *builder) placeBook(rawPath, rawFolder string) (lib, rel, why string) {
	op := oldPath(rawPath)
	if op == "" {
		// No book path on disk: place under the app's root folder (if any) as wanted.
		if rf := oldPath(rawFolder); rf != "" {
			for _, f := range b.folders {
				if b.mine(f) && f.Kind == "book" && f.OldPath == rf {
					return f.Path, "", ""
				}
			}
		}
		for _, f := range b.folders {
			if b.mine(f) && f.Kind == "book" {
				return f.Path, "", ""
			}
		}
		return "", "", "no book library folder is set for it"
	}
	best := -1
	for i, f := range b.folders {
		if !b.mine(f) || f.Kind != "book" || !under(op, f.OldPath) || op == f.OldPath {
			continue
		}
		if best < 0 || len(f.OldPath) > len(b.folders[best].OldPath) || len(f.OldPath) == len(b.folders[best].OldPath) && f.app != "" {
			best = i
		}
	}
	if best < 0 {
		// Try mapping directly through path rules into an already-known book Library folder.
		if mapped, ok := mapPathFor(b.rules, b.addr, op); ok {
			for _, l := range b.here {
				if l.Kind != "book" {
					continue
				}
				here := path.Clean(strings.ReplaceAll(l.Path, `\`, "/"))
				if under(mapped, here) && mapped != here {
					r := strings.TrimPrefix(strings.TrimPrefix(mapped, here), "/")
					if validBookRel(r) {
						return here, r, ""
					}
				}
			}
		}
		return b.outside(op)
	}
	f := b.folders[best]
	rest := strings.TrimPrefix(strings.TrimPrefix(op, f.OldPath), "/")
	if f.OldPath == "/" {
		rest = strings.TrimPrefix(op, "/")
	}
	if !validBookRel(rest) {
		return "", "", "its folder path inside the library folder is not usable"
	}
	return f.Path, rest, ""
}

func validBookRel(rel string) bool {
	if rel == "" {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, ".") {
			return false
		}
	}
	return true
}

func normBookKey(s string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		} else {
			space = true
		}
	}
	return b.String()
}

func bookMatchTokens(name, author string, ids map[string]string) []string {
	var out []string
	for _, k := range []string{"holyarrs", "isbn", "asin", "goodreads", "openlibrary"} {
		if v := strings.ToLower(strings.TrimSpace(ids[k])); v != "" {
			out = append(out, k+":"+v)
		}
	}
	if nt := normBookKey(name); nt != "" {
		if na := normBookKey(author); na != "" {
			out = append(out, "ta:"+nt+"|"+na)
		} else if len(out) == 0 {
			out = append(out, "t:"+nt)
		}
	}
	return out
}

func bookPlanDetail(bp *BookTitlePlan) string {
	parts := make([]string, 0, len(bp.Copies))
	for _, c := range bp.Copies {
		where := c.Library
		if c.Folder != "" {
			where = path.Join(c.Library, c.Folder)
		}
		seg := c.Form + " at " + where
		if !c.KeepUpToDate {
			seg += " (Keep up to date off)"
		}
		parts = append(parts, seg)
	}
	return strings.Join(parts, "; ")
}

func (b *builder) bookTitle(s *Snapshot, i int, t Title) {
	from := b.from("titles", i)
	name := clip(t.Name, maxName)
	if name == "" {
		b.not(GroupTitles, from, "(no name)", "no book title")
		return
	}
	ids := map[string]string{}
	idKeys := make([]string, 0, len(t.IDs))
	for k := range t.IDs {
		idKeys = append(idKeys, k)
	}
	sort.Strings(idKeys)
	for _, k := range idKeys {
		if c := clip(k, 20); c != "" && len(ids) < 10 {
			if v := clip(t.IDs[k], 60); v != "" {
				ids[c] = v
			}
		}
	}

	rawCopies := t.BookCopies
	if len(rawCopies) == 0 {
		rawCopies = []BookCopySnap{{Form: mediafiles.BookEbook, Path: t.Path, Folder: t.Folder, Monitored: t.Monitored, Profile: t.Profile, ProfileID: t.ProfileID}}
	}

	var copies []BookCopyPlan
	for _, c := range rawCopies {
		form := c.Form
		if form != mediafiles.BookAudiobook {
			form = mediafiles.BookEbook
		}
		lib, rel, why := b.placeBook(c.Path, c.Folder)
		if why != "" {
			b.not(GroupTitles, from, name, "not placed: "+why+"; add a path rule and plan again")
			continue
		}
		preset := b.presets[b.presetKey(s.Kind, c.ProfileID)]
		if preset != "" {
			lp := strings.ToLower(preset)
			if form == mediafiles.BookAudiobook && strings.Contains(lp, "ebook") && !strings.Contains(lp, "audiobook") {
				preset = ""
			} else if form == mediafiles.BookEbook && strings.Contains(lp, "audiobook") && !strings.Contains(lp, "ebook") {
				preset = ""
			}
		}
		if preset == "" {
			if form == mediafiles.BookAudiobook {
				preset = "Audiobook (standard)"
			} else {
				preset = "Ebook (EPUB first)"
			}
		}
		copies = append(copies, BookCopyPlan{
			Form:         form,
			Library:      lib,
			Folder:       rel,
			Preset:       preset,
			KeepUpToDate: c.Monitored,
			Files:        c.Files,
			From:         from,
		})
	}
	if len(copies) == 0 {
		return
	}

	tokens := bookMatchTokens(name, t.Author, ids)
	if len(tokens) == 0 {
		b.not(GroupTitles, from, name, "no book id or author to match it")
		return
	}

	// Merge into an already-planned book (for example ebook Readarr + audiobook Readarr).
	existingIdx := -1
	for _, tok := range tokens {
		if idx, ok := b.bookByMatch[tok]; ok {
			existingIdx = idx
			break
		}
	}
	if existingIdx >= 0 && existingIdx < len(b.items[GroupTitles].Items) {
		it := &b.items[GroupTitles].Items[existingIdx]
		if it.Title != nil && it.Title.Book != nil {
			addedAny := false
			for _, c := range copies {
				if !slices.ContainsFunc(it.Title.Book.Copies, func(have BookCopyPlan) bool { return have.Form == c.Form }) {
					it.Title.Book.Copies = append(it.Title.Book.Copies, c)
					addedAny = true
				}
			}
			for k, v := range ids {
				if it.Title.IDs[k] == "" {
					it.Title.IDs[k] = v
				}
			}
			for _, tok := range tokens {
				b.bookByMatch[tok] = existingIdx
			}
			it.Detail = bookPlanDetail(it.Title.Book)
			if addedAny {
				b.p.Mapped = append(b.p.Mapped, from)
			} else {
				b.not(GroupTitles, from, name, "the same book copy came from another app or twice from this one; it is imported once")
			}
			return
		}
	}

	primaryID := tokens[0]
	key := "title:book:" + primaryID
	tp := &TitlePlan{
		Kind:         "book",
		ID:           primaryID,
		IDs:          ids,
		Year:         t.Year,
		Library:      copies[0].Library,
		Folder:       copies[0].Folder,
		KeepUpToDate: copies[0].KeepUpToDate,
		Preset:       copies[0].Preset,
		App:          string(s.Kind),
		hasFiles:     len(copies[0].Files) > 0,
		Book:         &BookTitlePlan{Author: clip(t.Author, maxName), Copies: copies},
	}
	display := name
	if t.Author != "" {
		display = fmt.Sprintf("%s by %s", name, clip(t.Author, 80))
	}
	before := len(b.items[GroupTitles].Items)
	b.add(GroupTitles, Item{
		Key:    key,
		Name:   display,
		From:   from,
		Detail: bookPlanDetail(tp.Book),
		Title:  tp,
	})
	if len(b.items[GroupTitles].Items) > before {
		idx := len(b.items[GroupTitles].Items) - 1
		for _, tok := range tokens {
			b.bookByMatch[tok] = idx
		}
	}
}

func (b *builder) bookAuthors(s *Snapshot) {
	b.cover("book_authors")
	for i, a := range s.BookAuthors {
		from := b.from("book_authors", i)
		name := clip(a.Name, maxName)
		if name == "" || !a.Monitored {
			b.p.Mapped = append(b.p.Mapped, from)
			continue
		}
		norm := normBookKey(name)
		if norm == "" {
			b.p.Mapped = append(b.p.Mapped, from)
			continue
		}
		forms := cleanBookPlanForms(a.Forms)
		if idx, ok := b.bookFollowByName[norm]; ok && idx < len(b.items[GroupTitles].Items) {
			it := &b.items[GroupTitles].Items[idx]
			if it.BookFollow != nil {
				for _, f := range forms {
					if !slices.Contains(it.BookFollow.Formats, f) {
						it.BookFollow.Formats = append(it.BookFollow.Formats, f)
					}
				}
				slices.Sort(it.BookFollow.Formats)
				if it.BookFollow.SourceID == "" && a.SourceID != "" {
					it.BookFollow.SourceID = a.SourceID
				}
				it.Detail = "follow author (" + strings.Join(it.BookFollow.Formats, ", ") + ")"
				b.p.Mapped = append(b.p.Mapped, from)
				continue
			}
		}
		bf := &BookFollowPlan{
			Name:     name,
			SourceID: clip(a.SourceID, 60),
			Formats:  forms,
			IDs:      a.IDs,
		}
		before := len(b.items[GroupTitles].Items)
		b.add(GroupTitles, Item{
			Key:        "book_follow:" + norm,
			Name:       "Follow " + name,
			From:       from,
			Detail:     "follow author (" + strings.Join(forms, ", ") + ")",
			BookFollow: bf,
		})
		if len(b.items[GroupTitles].Items) > before {
			b.bookFollowByName[norm] = len(b.items[GroupTitles].Items) - 1
		}
	}
}

func cleanBookPlanForms(in []string) []string {
	var out []string
	for _, f := range in {
		if (f == mediafiles.BookEbook || f == mediafiles.BookAudiobook) && !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		return []string{mediafiles.BookEbook, mediafiles.BookAudiobook}
	}
	slices.Sort(out)
	return out
}
