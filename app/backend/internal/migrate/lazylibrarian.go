package migrate

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// lazyLibrarianReader reads LazyLibrarian via its HTTP API (?apikey=...&cmd=...)
// or from a lazylibrarian.db backup.
type lazyLibrarianReader struct{}

func (lazyLibrarianReader) Kind() Kind { return LazyLibrarian }

func (lazyLibrarianReader) client(src Source) (*apiClient, error) {
	return newAPIClient(src, nil)
}

func (lazyLibrarianReader) apiCall(ctx context.Context, c *apiClient, key, cmd string, extra url.Values) ([]byte, error) {
	q := url.Values{"apikey": {key}, "cmd": {cmd}}
	for k, vs := range extra {
		for _, v := range vs {
			q.Add(k, v)
		}
	}
	b, _, _, err := c.do(ctx, "GET", "/api", q, nil)
	if err != nil {
		return nil, err
	}
	low := strings.ToLower(strings.TrimSpace(string(b)))
	if strings.Contains(low, "invalid api key") || strings.Contains(low, "missing api key") || strings.Contains(low, "apikey required") {
		return nil, ErrBadKey
	}
	return b, nil
}

func (r lazyLibrarianReader) Probe(ctx context.Context, src Source) (Info, error) {
	if src.Via() == ViaBackup {
		b, err := openBackup(src, []string{"lazylibrarian.db"})
		if err != nil {
			return Info{}, err
		}
		defer b.close()
		db, err := b.db("lazylibrarian.db")
		if err != nil {
			return Info{}, err
		}
		defer db.Close()
		var notes []string
		t := table{db: db, lim: b.lim, notes: &notes}
		if !t.exists(ctx, "authors") || !t.exists(ctx, "books") {
			return Info{}, ErrWrongApp
		}
		return Info{Kind: LazyLibrarian, Via: ViaBackup, Notes: notes}, nil
	}
	c, err := r.client(src)
	if err != nil {
		return Info{}, err
	}
	b, err := r.apiCall(ctx, c, src.Key, "getVersion", nil)
	if err != nil {
		return Info{}, err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return Info{}, ErrWrongApp
	}
	m = lower(m)
	ver := str(first(m, "current_version", "version"))
	if ver == "" && str(m["install_type"]) == "" && !strings.Contains(strings.ToLower(string(b)), "lazylibrarian") {
		return Info{}, ErrWrongApp
	}
	return Info{Kind: LazyLibrarian, Via: ViaAPI, Version: ver}, nil
}

func (r lazyLibrarianReader) Read(ctx context.Context, src Source) (*Snapshot, error) {
	if src.Via() == ViaBackup {
		return r.fromBackup(ctx, src)
	}
	return r.fromAPI(ctx, src)
}

func (r lazyLibrarianReader) fromAPI(ctx context.Context, src Source) (*Snapshot, error) {
	c, err := r.client(src)
	if err != nil {
		return nil, err
	}
	vb, err := r.apiCall(ctx, c, src.Key, "getVersion", nil)
	if err != nil {
		return nil, err
	}
	var vm map[string]any
	if err := json.Unmarshal(vb, &vm); err != nil {
		return nil, ErrWrongApp
	}
	vm = lower(vm)
	ver := str(first(vm, "current_version", "version"))
	if ver == "" && str(vm["install_type"]) == "" && !strings.Contains(strings.ToLower(string(vb)), "lazylibrarian") {
		return nil, ErrWrongApp
	}

	readRows := func(cmd string) ([]map[string]any, error) {
		b, err := r.apiCall(ctx, c, src.Key, cmd, nil)
		if err != nil {
			return nil, err
		}
		var raw []any
		if err := json.Unmarshal(b, &raw); err != nil {
			return nil, ErrBadAnswer
		}
		if len(raw) > c.lim.MaxRows {
			return nil, ErrTooBig
		}
		out := make([]map[string]any, 0, len(raw))
		for _, e := range raw {
			if m, ok := e.(map[string]any); ok {
				out = append(out, lower(m))
			}
		}
		return out, nil
	}

	authors, err := readRows("getIndex")
	if err != nil {
		return nil, err
	}
	books, err := readRows("getAllBooks")
	if err != nil {
		return nil, err
	}

	cfg := map[string]string{}
	readCfg := func(group, name string) string {
		q := url.Values{"name": {name}}
		if group != "" {
			q.Set("group", group)
		}
		b, err := r.apiCall(ctx, c, src.Key, "readCFG", q)
		if err != nil {
			return ""
		}
		var s string
		if json.Unmarshal(b, &s) == nil {
			return strings.TrimSpace(s)
		}
		var m map[string]any
		if json.Unmarshal(b, &m) == nil {
			m = lower(m)
			return strings.TrimSpace(str(first(m, strings.ToLower(name), "value", "result")))
		}
		return strings.Trim(strings.TrimSpace(string(b)), `"`)
	}
	for _, kv := range [][2]string{
		{"General", "EBOOK_DIR"}, {"General", "AUDIO_DIR"}, {"General", "DOWNLOAD_DIR"},
		{"QBITTORRENT", "QBITTORRENT_HOST"}, {"QBITTORRENT", "QBITTORRENT_PORT"}, {"QBITTORRENT", "QBITTORRENT_USER"}, {"QBITTORRENT", "QBITTORRENT_LABEL"},
		{"SABNZBD", "SAB_HOST"}, {"SABNZBD", "SAB_PORT"}, {"SABNZBD", "SAB_CAT"},
	} {
		if v := readCfg(kv[0], kv[1]); v != "" && !strings.EqualFold(v, "error") && !strings.Contains(strings.ToLower(v), "unknown") {
			cfg[strings.ToLower(kv[1])] = v
		}
	}
	return buildLazyLibrarian(ver, authors, books, cfg, nil), nil
}

func (r lazyLibrarianReader) fromBackup(ctx context.Context, src Source) (*Snapshot, error) {
	b, err := openBackup(src, []string{"lazylibrarian.db"})
	if err != nil {
		return nil, err
	}
	defer b.close()
	db, err := b.db("lazylibrarian.db")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var notes []string
	t := table{db: db, lim: b.lim, notes: &notes}
	if !t.exists(ctx, "authors") || !t.exists(ctx, "books") {
		return nil, ErrWrongApp
	}
	authors, err := t.all(ctx, "authors")
	if err != nil {
		return nil, err
	}
	books, err := t.all(ctx, "books")
	if err != nil {
		return nil, err
	}
	return buildLazyLibrarian("", authors, books, map[string]string{}, notes), nil
}

func llActiveStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "have", "open", "wanted", "snatched", "active", "loading":
		return true
	}
	return false
}

func llFileDir(p string) string {
	p = strings.TrimSpace(strings.ReplaceAll(p, `\`, "/"))
	if p == "" {
		return ""
	}
	if bookFormFromExt(p) != "" {
		return path.Dir(p)
	}
	return strings.TrimRight(p, "/")
}

func buildLazyLibrarian(version string, authors, books []map[string]any, cfg map[string]string, notes []string) *Snapshot {
	s := &Snapshot{Version: version, Notes: notes}
	seenFolders := map[string]bool{}
	addFolder := func(p string) {
		p = oldPath(p)
		if p != "" && !seenFolders[p] {
			seenFolders[p] = true
			s.Folders = append(s.Folders, Folder{Path: p})
		}
	}
	ebookRoot := oldPath(cfg["ebook_dir"])
	audioRoot := oldPath(cfg["audio_dir"])
	addFolder(ebookRoot)
	addFolder(audioRoot)

	// Optional qBittorrent / SABnzbd client details from config (secrets never kept).
	if host := strings.TrimSpace(cfg["qbittorrent_host"]); host != "" {
		cleanHost := strings.TrimPrefix(strings.TrimPrefix(host, "http://"), "https://")
		cleanHost = strings.TrimRight(cleanHost, "/")
		port := num(cfg["qbittorrent_port"])
		if i := strings.IndexByte(cleanHost, ':'); i >= 0 {
			if port == 0 {
				port = num(cleanHost[i+1:])
			}
			cleanHost = cleanHost[:i]
		}
		set := map[string]any{"host": cleanHost, "port": port, "useSsl": strings.HasPrefix(host, "https://")}
		if u := cfg["qbittorrent_user"]; u != "" {
			set["username"] = u
		}
		if cat := cfg["qbittorrent_label"]; cat != "" {
			set["bookCategory"] = cat
		}
		s.DownloadClients = append(s.DownloadClients, Provider{
			Name: "qBittorrent", Kind: "QBittorrent", Enabled: true, Protocol: "torrent",
			Settings: set, NeedsReentry: []string{"password"},
		})
	}
	if host := strings.TrimSpace(cfg["sab_host"]); host != "" {
		cleanHost := strings.TrimPrefix(strings.TrimPrefix(host, "http://"), "https://")
		cleanHost = strings.TrimRight(cleanHost, "/")
		port := num(cfg["sab_port"])
		if i := strings.IndexByte(cleanHost, ':'); i >= 0 {
			if port == 0 {
				port = num(cleanHost[i+1:])
			}
			cleanHost = cleanHost[:i]
		}
		set := map[string]any{"host": cleanHost, "port": port, "useSsl": strings.HasPrefix(host, "https://")}
		if cat := cfg["sab_cat"]; cat != "" {
			set["bookCategory"] = cat
		}
		s.DownloadClients = append(s.DownloadClients, Provider{
			Name: "SABnzbd", Kind: "Sabnzbd", Enabled: true, Protocol: "usenet",
			Settings: set, NeedsReentry: []string{"apiKey"},
		})
	}

	authorNameByID := map[string]string{}
	authorForms := map[string]map[string]bool{}
	for _, a := range authors {
		aid := clip(str(a["authorid"]), 60)
		name := clip(str(a["authorname"]), maxName)
		if aid != "" && name != "" {
			authorNameByID[aid] = name
		}
	}

	// Derive root folders from book files when EBOOK_DIR/AUDIO_DIR were absent.
	if len(s.Folders) == 0 {
		for _, bm := range books {
			for _, fp := range []string{str(bm["bookfile"]), str(bm["audiofile"])} {
				dir := llFileDir(fp)
				if dir == "" {
					continue
				}
				parent := path.Dir(dir)
				grand := path.Dir(parent)
				if grand != "" && grand != "/" && grand != "." {
					addFolder(grand)
				} else if parent != "" && parent != "/" && parent != "." {
					addFolder(parent)
				}
			}
		}
	}

	var seq int64
	for _, bm := range books {
		seq++
		title := clip(str(first(bm, "bookname", "title")), maxName)
		if title == "" {
			continue
		}
		aid := clip(str(bm["authorid"]), 60)
		author := clip(str(bm["authorname"]), maxName)
		if author == "" {
			author = authorNameByID[aid]
		}

		eFile := strings.TrimSpace(str(bm["bookfile"]))
		aFile := strings.TrimSpace(str(bm["audiofile"]))
		eStatus := str(bm["status"])
		aStatus := str(bm["audiostatus"])
		wantEbook := eFile != "" || llActiveStatus(eStatus)
		wantAudio := aFile != "" || llActiveStatus(aStatus)
		if !wantEbook && !wantAudio {
			continue
		}

		ids := map[string]string{}
		if v := clip(str(bm["holyarrsid"]), 60); v != "" {
			ids["holyarrs"] = v
		}
		if isbn := cleanISBN(str(first(bm, "bookisbn", "isbn", "isbn13"))); isbn != "" {
			ids["isbn"] = isbn
		}
		if asin := clip(strings.ToUpper(str(first(bm, "bookasin", "asin"))), 20); asin != "" {
			ids["asin"] = asin
		}
		if v := clip(str(first(bm, "openlibraryid", "workid")), 60); v != "" {
			ids["openlibrary"] = v
		}
		if v := clip(str(bm["bookid"]), 60); v != "" {
			if strings.HasPrefix(strings.ToLower(v), "bk-") {
				ids["holyarrs"] = v
			} else if strings.HasPrefix(strings.ToLower(v), "ol") {
				ids["openlibrary"] = v
			} else if isDigits(v) {
				ids["goodreads"] = v
			}
		}

		var copies []BookCopySnap
		addForm := func(form string) {
			if author == "" {
				return
			}
			k := strings.ToLower(author)
			if authorForms[k] == nil {
				authorForms[k] = map[string]bool{}
			}
			authorForms[k][form] = true
		}
		if wantEbook {
			p := llFileDir(eFile)
			root := folderOf(p, s.Folders)
			if p == "" && ebookRoot != "" {
				p = path.Join(ebookRoot, author, title)
				root = ebookRoot
			}
			var files []string
			if eFile != "" {
				files = []string{eFile}
			}
			copies = append(copies, BookCopySnap{
				Form:      mediafiles.BookEbook,
				Path:      p,
				Folder:    root,
				Monitored: llActiveStatus(eStatus) || eFile != "",
				Files:     files,
			})
			addForm(mediafiles.BookEbook)
		}
		if wantAudio {
			p := llFileDir(aFile)
			root := folderOf(p, s.Folders)
			if p == "" && audioRoot != "" {
				p = path.Join(audioRoot, author, title)
				root = audioRoot
			}
			if root == "" && ebookRoot != "" && p == "" {
				p = path.Join(ebookRoot, author, title)
				root = ebookRoot
			}
			var files []string
			if aFile != "" {
				files = []string{aFile}
			}
			copies = append(copies, BookCopySnap{
				Form:      mediafiles.BookAudiobook,
				Path:      p,
				Folder:    root,
				Monitored: llActiveStatus(aStatus) || aFile != "",
				Files:     files,
			})
			addForm(mediafiles.BookAudiobook)
		}

		t := Title{
			SourceID:   seq,
			Kind:       "book",
			Name:       title,
			Author:     author,
			Year:       yearFromDate(str(bm["bookdate"])),
			IDs:        ids,
			Path:       copies[0].Path,
			Folder:     copies[0].Folder,
			Monitored:  copies[0].Monitored,
			BookCopies: copies,
		}
		if len(t.IDs) == 0 {
			t.IDs = nil
		}
		s.Titles = append(s.Titles, t)
	}

	for _, a := range authors {
		name := clip(str(a["authorname"]), maxName)
		if name == "" {
			continue
		}
		aid := clip(str(a["authorid"]), 60)
		var forms []string
		for f := range authorForms[strings.ToLower(name)] {
			forms = append(forms, f)
		}
		if len(forms) == 0 {
			forms = []string{mediafiles.BookEbook, mediafiles.BookAudiobook}
		}
		slices.Sort(forms)
		ba := BookAuthor{
			Name:      name,
			Monitored: llActiveStatus(str(a["status"])),
			Forms:     forms,
		}
		if aid != "" {
			ba.IDs = map[string]string{}
			if strings.HasPrefix(strings.ToLower(aid), "au-") {
				ba.SourceID = aid
				ba.IDs["holyarrs"] = aid
			} else if strings.HasPrefix(strings.ToLower(aid), "ol") {
				ba.IDs["openlibrary"] = aid
			} else {
				ba.IDs["goodreads"] = aid
			}
		}
		s.BookAuthors = append(s.BookAuthors, ba)
	}

	return s
}

// Keep unused errors import away if unneeded.
var _ = errors.New
