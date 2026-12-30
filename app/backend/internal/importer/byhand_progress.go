package importer

// ByHandProgress is one live message of an import by hand: how many files of
// the request are through, the file being worked on, and the last one's result.
type ByHandProgress struct {
	Run    string        `json:"run"` // as the page sent it
	Done   int           `json:"done"`
	Path   string        `json:"path,omitempty"` // empty once every file is through
	Result *ByHandResult `json:"result,omitempty"`
}

// maxByHandRun bounds the name a page gives its run.
const maxByHandRun = 64

// tellByHand sends the progress of a run that asked for it: out holds the
// results so far and next is the file that comes now. One message per file, so
// a big import does not crowd the live stream.
func (im *Importer) tellByHand(out []ByHandResult, next string) {
	if im.byHandRun == "" {
		return
	}
	p := ByHandProgress{Run: im.byHandRun, Done: len(out), Path: next}
	if len(out) > 0 {
		last := out[len(out)-1]
		p.Result = &last
	}
	im.publish("manual_import", p)
}
