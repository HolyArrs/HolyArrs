package importer

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/books"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// importBook places a finished ebook or audiobook download (single-file or
// multi-part) into its Books Library folder. An audiobook is never marked
// in_library while parts are missing, and a crash or read-only/full disk leaves
// the source whole and no partial book recorded in the Library.
func (im *Importer) importBook(ctx context.Context, d domain.Download, dr domain.Downloader, dryRun bool, by domain.Actor) (*mediafiles.Import, error) {
	return im.importBookWith(ctx, d, dr, dryRun, false, by)
}

func (im *Importer) importBookWith(ctx context.Context, d domain.Download, dr domain.Downloader, dryRun, confirmed bool, by domain.Actor) (*mediafiles.Import, error) {
	db := im.Store.Read()
	var sl mediafiles.Slot
	var ver mediafiles.Version
	var it mediafiles.Item
	var ti mediafiles.Title
	var lf mediafiles.LibraryFolder
	var pr mediafiles.PickRules
	if err := database.Get(ctx, db, "slots", d.SlotIDs[0], &sl); err != nil {
		return nil, err
	}
	okState := sl.State == mediafiles.SlotDownloading || sl.State == mediafiles.SlotImporting || (confirmed && sl.State == mediafiles.SlotNeedsADecision)
	if !dryRun && !okState {
		return nil, fmt.Errorf("slot %d is %s; nothing to import", sl.ID, sl.State)
	}
	if !dryRun && !confirmed && sl.ActiveDownloadID != nil && *sl.ActiveDownloadID != d.ID {
		return nil, fmt.Errorf("slot %d waits for download %d, not %d; nothing to import", sl.ID, *sl.ActiveDownloadID, d.ID)
	}
	for _, g := range []struct {
		table string
		id    int64
		dst   any
	}{
		{"versions", sl.VersionID, &ver},
		{"items", sl.ItemID, &it},
	} {
		if err := database.Get(ctx, db, g.table, g.id, g.dst); err != nil {
			return nil, err
		}
	}
	if err := database.Get(ctx, db, "titles", it.TitleID, &ti); err != nil {
		return nil, err
	}
	if err := database.Get(ctx, db, "library_folders", ver.LibraryFolderID, &lf); err != nil {
		return nil, err
	}
	if lf.LookOnly {
		return nil, mediafiles.ErrLookOnly
	}
	if err := database.Get(ctx, db, "pick_rules", ver.PickRulesID, &pr); err != nil {
		return nil, err
	}
	ns, err := mediafiles.ReadNaming(ctx, db)
	if err != nil {
		return nil, err
	}
	rules, err := ReadFileRules(ctx, db)
	if err != nil {
		return nil, err
	}
	meta, err := mediafiles.BookNamingMetaOf(ctx, db, ti.ID)
	if err != nil {
		return nil, err
	}
	relName := ""
	if d.ReleaseID != nil {
		var rel domain.Release
		if database.Get(ctx, db, "releases", *d.ReleaseID, &rel) == nil {
			relName = rel.Name
		}
	}

	root, rootOK := domain.MapPath(d.SavePath, dr.PathMap)
	prior, err := database.Select[mediafiles.Import](ctx, db, "imports", "download_id = ? AND state = 'placing' ORDER BY id DESC LIMIT 1", d.ID)
	if err != nil {
		return nil, err
	}
	if len(prior) == 1 && !dryRun {
		im.restoreMoves(ctx, lf, &prior[0])
		if err := im.folderThere(ctx, lf, false, d.ID, by); err != nil {
			return nil, err
		}
	}
	sweepPlaces(ctx, db, placesOf(prior))

	imp := &mediafiles.Import{
		DownloadID: &d.ID, FromPath: root, Kind: "book",
		Plan: []mediafiles.PlanStep{}, Result: []mediafiles.PlaceResult{},
		Mode: "dry_run", State: "planned",
	}
	if !dryRun {
		imp.Mode = "auto"
	}

	failCard := func(reason string) (*mediafiles.Import, error) {
		imp.State = "failed"
		if dryRun {
			return imp, nil
		}
		if err := im.Store.Write(ctx, func(tx *sql.Tx) error {
			if imp.ID > 0 {
				if err := database.Update(tx, "imports", imp, by); err != nil {
					return err
				}
			} else if _, err := database.Insert(tx, "imports", imp, by); err != nil {
				return err
			}
			if sl.State == mediafiles.SlotDownloading || sl.State == mediafiles.SlotNeedsADecision {
				if sl.State == mediafiles.SlotDownloading {
					if err := mediafiles.MoveSlotTx(tx, sl.ID, mediafiles.SlotImporting, "importing", by); err != nil {
						return err
					}
				}
			}
			return mediafiles.MoveSlotTx(tx, sl.ID, mediafiles.SlotNeedsADecision, reason, by)
		}); err != nil {
			return imp, err
		}
		im.publish("slot", map[string]any{"id": sl.ID, "state": mediafiles.SlotNeedsADecision, "reason": reason})
		slotID, dlID, titleID := sl.ID, d.ID, ti.ID
		e := &domain.Event{
			Actor: by, Kind: "import_failed", TitleID: &titleID, SlotID: &slotID, DownloadID: &dlID,
			Summary:  "Import failed: " + reason,
			Data:     map[string]any{"import_id": imp.ID, "from": imp.FromPath, "format": ver.BookFormat, "reason": reason},
			GroupKey: "slot:" + strconv.FormatInt(slotID, 10),
		}
		if im.Store.AddEvent(ctx, e) == nil {
			im.publish("event", e)
		}
		im.publish("import", imp)
		return imp, nil
	}

	if !rootOK {
		return failCard("the Downloader reported a folder with \"..\" in it")
	}
	if _, err := os.Stat(root); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return failCard(notThereWhy)
		}
		return failCard(unreadable(root, err))
	}

	// Check expected files reported by the Downloader before reading: a torrent
	// that says done while some parts are missing or still half-written must wait
	// and never be marked complete.
	if pendingWhy := bookPendingFiles(root, d.FilesSeen, ver.BookFormat); pendingWhy != "" {
		return failCard(pendingWhy)
	}

	cands, bad := candidates(root, d.FilesSeen)
	if len(d.FilesSeen) > 0 {
		if len(cands) == 0 && len(bad) > 0 {
			return failCard("the download's files point outside its folder")
		}
	} else if len(cands) == 0 {
		cands, _ = Scan(root)
	}
	var unpacked []Candidate
	cleanup := func() {}
	unpackWhy := ""
	if hasArchiveCandidates(cands) && !hasDirectBookFiles(cands, ver.BookFormat) {
		unpacked, cleanup, unpackWhy = unpackRars(ctx, d.ID, root, cands, rules, dryRun, ti.Name)
	}
	defer cleanup()

	if !dryRun && len(prior) == 0 && im.programsOnly(ctx, d, root, cands, unpacked, cleanup) {
		return nil, ErrProgramsOnly
	}
	if unpackWhy != "" {
		return failCard(unpackWhy)
	}

	var scanRoot, baseDir string
	var allowedAbs map[string]bool
	switch {
	case len(unpacked) > 0:
		if len(unpacked) == 1 {
			scanRoot = unpacked[0].Path
			baseDir = filepath.Dir(unpacked[0].Path)
		} else {
			scanRoot = commonCandidateDir(unpacked, root)
			baseDir = scanRoot
		}
	case len(d.FilesSeen) > 0:
		allowedAbs = make(map[string]bool, len(cands))
		for _, c := range cands {
			allowedAbs[filepath.Clean(c.Path)] = true
		}
		if len(cands) == 1 {
			scanRoot = cands[0].Path
			baseDir = filepath.Dir(cands[0].Path)
		} else {
			scanRoot = commonCandidateDir(cands, root)
			baseDir = scanRoot
		}
	default:
		scanRoot = root
		baseDir = root
		if fi, err := os.Stat(root); err == nil && !fi.IsDir() {
			baseDir = filepath.Dir(root)
		}
	}
	bf, readErr := ReadBookFolder(ctx, scanRoot)
	if readErr != nil {
		return failCard(bookReadErrWhy(readErr))
	}
	if allowedAbs != nil {
		bf = filterBookFolder(bf, baseDir, allowedAbs)
	}

	picked, extras, pickWhy := selectBookForm(bf, ver.BookFormat, pr.Body, confirmed)
	if pickWhy != "" {
		// If there were no book files at all, say clearly when the download held a video instead.
		if pickWhy == "no book files found in the download" && hasVideoCandidate(cands, unpacked) {
			pickWhy = "the download holds a video, not a book"
		}
		return failCard(pickWhy)
	}
	if !confirmed {
		names, authors, series, err := mediafiles.BookNamesOf(ctx, db, ti.ID)
		if err != nil {
			return nil, err
		}
		if why := checkBookContents(picked, ver, names, authors, series, meta.Editions); why != "" {
			return failCard(why)
		}
	}

	// Build naming facts and destination paths using the same shared functions
	// as book renaming so second narrations get distinct folders and a rename
	// right after an import has nothing to move.
	year := 0
	if ti.Year != nil {
		year = *ti.Year
	}
	allVers, err := mediafiles.VersionsOfTitle(ctx, db, ti.ID)
	if err != nil {
		return nil, err
	}
	folder := mediafiles.BookVersionFolders(ns, ti, year, allVers, meta)[ver.ID]
	if folder == "" {
		folder = mediafiles.BookFolderPath(ns, mediafiles.BookFactsFor(ti, year, ver, meta, "", 0, 1))
	}

	// Read all existing present files of THIS book Version before planning
	// (leaving any other form in the same folder untouched) and refuse to
	// overwrite protected copies.
	oldFiles, err := mediafiles.PresentBookFilesOfVersion(ctx, db, ver.ID)
	if err != nil {
		return nil, err
	}
	oldByPath := map[string]mediafiles.File{}
	for _, of := range oldFiles {
		if of.Protected {
			return failCard("the copy in place is protected; choose another Version for an upgrade")
		}
		oldByPath[strings.ToLower(filepath.Clean(filepath.Join(lf.Path, filepath.FromSlash(of.RelativePath))))] = of
	}

	mainSteps := make([]mediafiles.PlanStep, 0, len(picked.Parts))
	totalParts := 1
	if ver.BookFormat == mediafiles.BookAudiobook {
		totalParts = len(picked.Parts)
	}
	for i, part := range picked.Parts {
		src := filepath.Join(baseDir, filepath.FromSlash(part.Path))
		ext := filepath.Ext(part.Path)
		if ext == "" {
			ext = "." + strings.ToLower(part.Type)
		}
		partNum := 0
		if totalParts > 1 && ver.BookFormat == mediafiles.BookAudiobook {
			partNum = i + 1
		}
		pf := mediafiles.BookFactsFor(ti, year, ver, meta, ext, partNum, totalParts)
		targetName := mediafiles.BookFile(ns, pf)
		targetPath := filepath.Join(lf.Path, filepath.FromSlash(folder), targetName)
		mainSteps = append(mainSteps, mediafiles.PlanStep{
			SourceFile:    src,
			TargetPath:    targetPath,
			TargetSlotIDs: []int64{sl.ID},
			Method:        "hardlink",
			Confidence:    1,
			Why:           []string{"book " + ver.BookFormat},
		})
	}
	extraSteps := make([]mediafiles.PlanStep, 0, len(extras))
	extraUsed := map[string]bool{}
	for _, st := range mainSteps {
		extraUsed[strings.ToLower(filepath.Clean(st.TargetPath))] = true
	}
	for _, ex := range extras {
		src := filepath.Join(baseDir, filepath.FromSlash(ex.Path))
		dst := filepath.Join(lf.Path, filepath.FromSlash(folder), filepath.Base(ex.Path))
		key := strings.ToLower(filepath.Clean(dst))
		if extraUsed[key] {
			continue
		}
		// Never overwrite a companion file (such as cover.jpg) owned by another form
		// in the same folder; one owned by THIS Version being upgraded is replaced via heldEarly.
		if _, err := os.Lstat(dst); err == nil {
			if _, ownedHere := oldByPath[key]; !ownedHere {
				continue
			}
		}
		extraUsed[key] = true
		extraSteps = append(extraSteps, mediafiles.PlanStep{
			SourceFile:    src,
			TargetPath:    dst,
			TargetSlotIDs: []int64{sl.ID},
			Method:        "hardlink",
			Confidence:    1,
			Why:           []string{"book companion " + ex.Kind},
		})
	}

	plan := append(append([]mediafiles.PlanStep{}, mainSteps...), extraSteps...)
	markLinks(plan, dr)
	// Keep sources whole until every part is placed: never move source files in place.
	imp.Plan = plan
	if dryRun {
		return imp, nil
	}

	sweepPlaces(ctx, db, placesOf([]mediafiles.Import{{Plan: plan}}))
	lowSpace, release := im.guard(plan, lf.Path, cands, rules)
	lowSpace.unpackToo(unpacked)
	defer release()
	if lowSpace != nil {
		im.lowSpace(ctx, lowSpace, sl.ID, ti.ID, d.ID, by)
	}

	resumable := map[string]time.Time{}
	if len(prior) == 1 {
		imp.Meta = prior[0].Meta
		for _, r := range prior[0].Result {
			if r.Outcome == "placing" || r.Outcome == "placed" {
				resumable[r.SourceFile] = prior[0].CreatedAt
			}
		}
	}
	for _, st := range plan {
		r := mediafiles.PlaceResult{SourceFile: st.SourceFile, Outcome: "pending", PlacedBy: "none"}
		if st.Method == "hardlink" {
			r.Outcome = "placing"
		}
		imp.Result = append(imp.Result, r)
	}
	imp.State = "placing"
	movedSlot := false
	if err := im.Store.Write(ctx, func(tx *sql.Tx) error {
		if sl.State == mediafiles.SlotDownloading || (confirmed && sl.State == mediafiles.SlotNeedsADecision) {
			if err := mediafiles.MoveSlotTx(tx, sl.ID, mediafiles.SlotImporting, "importing", by); err != nil {
				return err
			}
			movedSlot = true
		}
		if imp.ID > 0 {
			return database.Update(tx, "imports", imp, by)
		}
		_, err := database.Insert(tx, "imports", imp, by)
		return err
	}); err != nil {
		return nil, err
	}
	if movedSlot {
		sl.State = mediafiles.SlotImporting
		im.publish("slot", map[string]any{"id": sl.ID, "state": mediafiles.SlotImporting})
	}
	if err := im.folderThere(ctx, lf, len(prior) == 0, d.ID, by); err != nil {
		return imp, err
	}

	now := time.Now().UTC()
	// Move aside any old files of this Version whose exact path collides with a new target.
	heldEarly := map[int64]string{}
	oldHeldAbs := map[int64]string{}
	rollbackAll := func() {
		for i, st := range plan {
			if i < len(imp.Result) && imp.Result[i].Outcome == "placed" {
				_ = os.Remove(st.TargetPath)
			}
		}
		for _, of := range oldFiles {
			if h, ok := oldHeldAbs[of.ID]; ok {
				orig := filepath.Join(lf.Path, filepath.FromSlash(of.RelativePath))
				_ = moveFile(h, orig)
				delete(oldHeldAbs, of.ID)
			} else if h, ok := heldEarly[of.ID]; ok {
				orig := filepath.Join(lf.Path, filepath.FromSlash(of.RelativePath))
				_ = moveFile(h, orig)
			}
		}
	}
	for i, st := range plan {
		key := strings.ToLower(filepath.Clean(st.TargetPath))
		of, collides := oldByPath[key]
		if !collides {
			continue
		}
		if _, already := heldEarly[of.ID]; already {
			continue
		}
		orig := filepath.Join(lf.Path, filepath.FromSlash(of.RelativePath))
		if _, err := os.Lstat(orig); err != nil {
			continue
		}
		to, err := holdPath(lf.Path, of.RelativePath, now)
		if err != nil {
			rollbackAll()
			return failCard("moving the old copy aside: " + err.Error())
		}
		if err := moveFile(orig, to); err != nil {
			rollbackAll()
			return failCard("moving the old copy aside: " + err.Error())
		}
		heldEarly[of.ID] = to
		if i < len(imp.Result) {
			imp.Result[i].HeldAside = to
		}
	}
	if len(heldEarly) > 0 {
		_ = im.Store.Write(ctx, func(tx *sql.Tx) error { return database.Update(tx, "imports", imp, by) })
	}

	// Place every planned file. If any main file fails (for example read-only or
	// full disk partway through an 80-part audiobook), clean up newly placed
	// partial files, restore any early-held old copy, and leave the Library untouched.
	placeErr := im.placeFiles(ctx, lf, imp, plan, resumable)
	mainPlaced, mainFailed := 0, 0
	var failReason string
	for i := 0; i < len(mainSteps); i++ {
		if i < len(imp.Result) && imp.Result[i].Outcome == "placed" {
			mainPlaced++
		} else {
			mainFailed++
			if failReason == "" && i < len(imp.Result) && imp.Result[i].Error != "" {
				failReason = imp.Result[i].Error
			}
		}
	}
	if placeErr != nil || mainFailed > 0 || mainPlaced < len(mainSteps) {
		rollbackAll()
		if placeErr != nil {
			var nt *NotThereError
			if errors.As(placeErr, &nt) {
				return imp, placeErr
			}
			if failReason == "" {
				failReason = placeErr.Error()
			}
		}
		if failReason == "" {
			failReason = fmt.Sprintf("could not place all book files (%d of %d placed)", mainPlaced, len(mainSteps))
		}
		if strings.HasPrefix(failReason, "not enough free space") {
			failReason = "nothing could be placed: not enough free space in the Library folder"
		}
		return failCard(failReason)
	}
	if err := im.stillThere(ctx, lf, imp, by); err != nil {
		rollbackAll()
		return imp, err
	}

	// All new parts landed cleanly: now move every remaining old file of THIS Version
	// (leaving the other form's files untouched) to the holding folder.
	oldReplaced := map[int64]string{}
	for _, of := range oldFiles {
		if h, ok := heldEarly[of.ID]; ok {
			oldHeldAbs[of.ID] = h
			if rp, err := filepath.Rel(lf.Path, h); err == nil {
				oldReplaced[of.ID] = filepath.ToSlash(rp)
			} else {
				oldReplaced[of.ID] = of.RelativePath + "#replaced-" + strconv.FormatInt(of.ID, 10)
			}
			continue
		}
		orig := filepath.Join(lf.Path, filepath.FromSlash(of.RelativePath))
		relPath := of.RelativePath + "#replaced-" + strconv.FormatInt(of.ID, 10)
		if _, err := os.Lstat(orig); err == nil {
			to, err := holdPath(lf.Path, of.RelativePath, now)
			if err != nil {
				rollbackAll()
				return failCard("moving the old copy aside: " + err.Error())
			}
			if err := moveFile(orig, to); err != nil {
				rollbackAll()
				return failCard("moving the old copy aside: " + err.Error())
			}
			oldHeldAbs[of.ID] = to
			if rp, err := filepath.Rel(lf.Path, to); err == nil {
				relPath = filepath.ToSlash(rp)
			}
		}
		oldReplaced[of.ID] = relPath
	}

	// Build File rows for all newly placed main parts and companion files.
	step := mediafiles.BookStepForFile(ver.BookFormat, picked.Type, bookPrimaryCodec(picked), picked.Bitrate)
	ge := mediafiles.BookGoodEnough(step, pr.Body)
	how := ""
	newMain := make([]mediafiles.File, 0, len(mainSteps))
	for i, st := range mainSteps {
		r := imp.Result[i]
		if how == "" {
			how = r.PlacedBy
			if r.FellBack {
				how += " (hardlink not possible)"
			}
		}
		rel, err := filepath.Rel(lf.Path, st.TargetPath)
		if err != nil {
			return imp, err
		}
		var size int64
		if fi, err := os.Stat(st.TargetPath); err == nil {
			size = fi.Size()
		}
		part := picked.Parts[i]
		info := map[string]any{
			"step":         step,
			"torrent_name": relName,
			"protocol":     dr.Protocol,
		}
		if ver.BookFormat == mediafiles.BookAudiobook {
			info[mediafiles.BookPartKey] = i + 1
			if part.LengthMS > 0 {
				info[mediafiles.BookLengthKey] = part.LengthMS
			}
			if part.Bitrate > 0 {
				info[mediafiles.BookBitrateKey] = part.Bitrate
			}
			if part.Codec != "" {
				info[mediafiles.BookCodecKey] = part.Codec
			}
		}
		rn := cmp.Or(relName, filepath.Base(st.SourceFile))
		newMain = append(newMain, mediafiles.File{
			RelativePath: filepath.ToSlash(rel),
			Size:         size,
			AddedAt:      now,
			Languages:    []string{},
			MediaInfo:    info,
			ReleaseName:  &rn,
			Origin:       "imported",
			PlacedBy:     r.PlacedBy,
			FellBack:     r.FellBack,
			Role:         "main",
			State:        "present",
		})
	}
	newExtras := make([]mediafiles.File, 0, len(extraSteps))
	for j, st := range extraSteps {
		idx := len(mainSteps) + j
		if idx >= len(imp.Result) || imp.Result[idx].Outcome != "placed" {
			continue
		}
		r := imp.Result[idx]
		rel, err := filepath.Rel(lf.Path, st.TargetPath)
		if err != nil {
			continue
		}
		var size int64
		if fi, err := os.Stat(st.TargetPath); err == nil {
			size = fi.Size()
		}
		role := "info"
		if j < len(extras) && extras[j].Kind == books.ExtraPicture {
			role = "artwork"
		}
		newExtras = append(newExtras, mediafiles.File{
			RelativePath: filepath.ToSlash(rel),
			Size:         size,
			AddedAt:      now,
			Languages:    []string{},
			MediaInfo:    map[string]any{},
			Origin:       "imported",
			PlacedBy:     r.PlacedBy,
			FellBack:     r.FellBack,
			Role:         role,
			State:        "present",
		})
	}

	reason := "placed by " + how
	if len(oldFiles) > 0 {
		reason += "; replaced previous " + ver.BookFormat
	}
	var firstID int64
	var slotTo mediafiles.SlotState
	err = im.Store.Write(ctx, func(tx *sql.Tx) error {
		var err error
		firstID, slotTo, err = mediafiles.ReplaceBookImportTx(ctx, tx, mediafiles.ReplaceBookImport{
			VersionID:       ver.ID,
			LibraryFolderID: lf.ID,
			SlotID:          sl.ID,
			OldFolder:       ver.FolderName,
			NewFolder:       folder,
			NewMain:         newMain,
			NewExtras:       newExtras,
			OldReplaced:     oldReplaced,
			GoodEnough:      ge,
			KeepUpToDate:    mediafiles.SlotKept(sl, it.KeepUpToDate, ver.KeepUpToDate),
			Reason:          reason,
			Now:             now,
			By:              by,
		})
		if err != nil {
			return err
		}
		imp.State = "done"
		return database.Update(tx, "imports", imp, by)
	})
	if err != nil {
		rollbackAll()
		return imp, err
	}

	var oldMain []mediafiles.File
	var oldMainIDs []int64
	for _, of := range oldFiles {
		if of.Role == "main" {
			oldMain = append(oldMain, of)
			oldMainIDs = append(oldMainIDs, of.ID)
		}
	}

	// Emit ONE import_done event (and ONE file_replaced event when upgrading),
	// never one per audiobook part.
	im.publish("slot", map[string]any{"id": sl.ID, "state": slotTo, "reason": reason})
	formWord := "ebook"
	if ver.BookFormat == mediafiles.BookAudiobook {
		formWord = "audiobook"
	}
	summary := fmt.Sprintf("Import done: %s placed by %s", formWord, how)
	if len(newMain) > 1 {
		summary = fmt.Sprintf("Import done: %s (%d parts) placed by %s", formWord, len(newMain), how)
	}
	var totalBytes int64
	for _, nf := range newMain {
		totalBytes += nf.Size
	}
	slotID, dlID, titleID := sl.ID, d.ID, ti.ID
	ev := &domain.Event{
		Actor: by, Kind: "import_done", TitleID: &titleID, SlotID: &slotID, DownloadID: &dlID,
		Summary: summary,
		Data: map[string]any{
			"import_id":   imp.ID,
			"format":      ver.BookFormat,
			"book_format": ver.BookFormat,
			"version_id":  ver.ID,
			"parts":       len(newMain),
			"size_bytes":  totalBytes,
			"from":        imp.FromPath,
			"paths":       planPaths(imp.Plan),
			"result":      imp.Result,
		},
		GroupKey: "slot:" + strconv.FormatInt(slotID, 10),
	}
	if len(oldMain) > 0 && firstID > 0 {
		im.markUpgrade(ctx, ev.Data, map[int64]int64{oldMain[0].ID: firstID})
		var oldBytes int64
		for _, of := range oldMain {
			oldBytes += of.Size
		}
		if oldBytes > 0 {
			ev.Data["old_size"] = oldBytes
		}
		if totalBytes > 0 {
			ev.Data["new_size"] = totalBytes
		}
	}
	if im.Store.AddEvent(ctx, ev) == nil {
		im.publish("event", ev)
	}

	if len(oldMain) > 0 && firstID > 0 {
		repData := map[string]any{
			"old_file_id":  oldMain[0].ID,
			"old_file_ids": oldMainIDs,
			"new_file_id":  firstID,
			"format":       ver.BookFormat,
			"old_parts":    len(oldMain),
			"new_parts":    len(newMain),
			"moved_to":     oldHeldAbs[oldMain[0].ID],
			"from":         oldMain[0].RelativePath,
		}
		var notified []ReplacedFile
		for _, of := range oldFiles {
			notified = append(notified, replacedFileBefore(lf.Path, oldHeldAbs[of.ID], of.RelativePath, titleID, of.Size))
			dropReplaced(ctx, im.Store, of.ID, repData, by)
		}
		re := &domain.Event{
			Actor: by, Kind: "file_replaced", TitleID: &titleID, SlotID: &slotID, DownloadID: &dlID,
			Summary:  fmt.Sprintf("Replaced %s with a better copy", formWord),
			Data:     repData,
			GroupKey: "slot:" + strconv.FormatInt(slotID, 10),
		}
		if im.Store.AddEvent(ctx, re) == nil {
			im.publish("event", re)
		}
		im.notifyReplaced(ctx, notified)
	}

	im.publish("import", imp)
	if im.OnImported != nil {
		im.OnImported(ctx, d.ID)
	}
	return imp, nil
}
