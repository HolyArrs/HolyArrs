package mediafiles

import "strings"

// FileLanguages is what language trait tests read for a File in the
// Library: its audio track languages, else the Version's audio languages;
// nil when neither is known (the tests then read the name).
func FileLanguages(mediaInfo map[string]any, version []string) []string {
	var out []string
	if list, ok := mediaInfo["audio_languages"].([]any); ok {
		for _, v := range list {
			if s, ok := v.(string); ok && s != "" {
				out = append(out, s)
			}
		}
	}
	if len(out) == 0 && len(version) > 0 {
		out = version
	}
	return out
}

// FileSubtitles is what subtitle trait tests read for a File in the
// Library: the subtitle languages of the tracks inside the video, as the
// importer stored them. Subtitle files beside the video are not read: the
// Subtitles module sits above the layers that judge files, and what it
// adds changes only what a page shows, never the stored facts. nil when
// the file has not been inspected (or not to the end), so a test cannot
// tell; an empty list when it is known to have none.
func FileSubtitles(mediaInfo map[string]any) []string {
	if st, ok := mediaInfo["inspection_status"].(string); ok && st != "complete" {
		// A header the reader could not follow to the end hides tracks.
		return nil
	}
	out := []string{}
	// Facts of older versions keep the languages under "subtitles", as a
	// list or one "en/fr" string.
	key := "subtitle_languages"
	if _, ok := mediaInfo[key]; !ok {
		key = "subtitles"
	}
	switch list := mediaInfo[key].(type) {
	case []string:
		for _, s := range list {
			if s != "" {
				out = append(out, s)
			}
		}
	case []any:
		for _, v := range list {
			if s, ok := v.(string); ok && s != "" {
				out = append(out, s)
			}
		}
	case string:
		for _, s := range strings.FieldsFunc(list, func(r rune) bool { return r == '/' || r == ',' }) {
			if s = strings.ToLower(strings.TrimSpace(s)); s != "" {
				out = append(out, s)
			}
		}
		if len(out) == 0 {
			return nil
		}
	default:
		return nil
	}
	return out
}
