package mediafiles

import (
	"slices"
	"strings"
)

// EbookLadder is the ebook quality ladder, low to high.
var EbookLadder = []string{"pdf", "mobi", "azw3", "epub"}

// AudiobookLadder is the audiobook quality ladder, low to high:
// under 64 kbps, 64 to 96 kbps, 128 kbps and up, and lossless.
var AudiobookLadder = []string{"audio_low", "audio_mid", "audio_high", "audio_lossless"}

// Book Pick rules preset names.
const (
	EbookFirstName        = "Ebook (EPUB first)"
	AudiobookStandardName = "Audiobook (standard)"
)

var (
	ebookTraits     = traitSet("epub", "azw3", "mobi", "pdf", "retail", "dual_form")
	audiobookTraits = traitSet("m4b", "mp3", "aac", "opus", "flac", "unabridged", "abridged", "full_cast", "dramatized", "dual_form")
)

var bookStepPlain = map[string]string{
	"pdf":            "PDF",
	"mobi":           "MOBI",
	"azw3":           "AZW3 (Kindle)",
	"epub":           "EPUB",
	"audio_low":      "Low bitrate (under 64 kbps)",
	"audio_mid":      "Standard (64 to 96 kbps)",
	"audio_high":     "High bitrate (128 kbps and up)",
	"audio_lossless": "Lossless (FLAC)",
}

// IsEbookRules reports whether Pick rules judge ebooks.
func IsEbookRules(b PickRulesBody) bool {
	return slices.ContainsFunc(b.Steps, func(s Step) bool { return s.Quality == "epub" })
}

// IsAudiobookRules reports whether Pick rules judge audiobooks.
func IsAudiobookRules(b PickRulesBody) bool {
	return slices.ContainsFunc(b.Steps, func(s Step) bool { return s.Quality == "audio_high" })
}

// IsBookRules reports whether Pick rules judge ebooks or audiobooks.
func IsBookRules(b PickRulesBody) bool {
	return IsEbookRules(b) || IsAudiobookRules(b)
}

// IsBookKinds reports whether a kinds list is for ebooks or audiobooks.
func IsBookKinds(kinds []string) bool {
	return slices.Contains(kinds, BookEbook) || slices.Contains(kinds, BookAudiobook)
}

// BookRulesFit reports whether Pick rules b match the given book form
// ("ebook" or "audiobook").
func BookRulesFit(b PickRulesBody, format string) bool {
	switch format {
	case BookEbook:
		return IsEbookRules(b)
	case BookAudiobook:
		return IsAudiobookRules(b)
	}
	return false
}

// EbookFirst returns the ready-made ebook Pick rules preset.
func EbookFirst() PickRulesBody {
	steps := make([]Step, len(EbookLadder))
	for i, q := range EbookLadder {
		steps[i] = Step{Quality: q, Allowed: true}
	}
	return PickRulesBody{
		Steps:            steps,
		GoodEnoughAt:     "epub",
		Traits:           []TraitPoints{{Trait: "epub", Points: 10}, {Trait: "azw3", Points: 5}, {Trait: "dual_form", Points: -5}},
		MustHave:         []string{},
		Never:            []string{"sample", "executable", "password_protected"},
		MinPoints:        -10,
		SizeLimits:       map[string]SizeLimit{},
		Protocol:         ProtocolRule{Prefer: "either"},
		Language:         LanguageRule{Wanted: []string{}, OriginalOK: true},
		Order:            "quality_then_points",
		UpgradeMinPoints: 10,
		ProperPolicy:     ProperPolicy{Mode: "take_any"},
	}
}

// AudiobookStandard returns the ready-made audiobook Pick rules preset.
func AudiobookStandard() PickRulesBody {
	allowed := map[string]bool{"audio_mid": true, "audio_high": true, "audio_lossless": true}
	steps := make([]Step, len(AudiobookLadder))
	for i, q := range AudiobookLadder {
		steps[i] = Step{Quality: q, Allowed: allowed[q]}
	}
	return PickRulesBody{
		Steps:            steps,
		GoodEnoughAt:     "audio_high",
		Traits:           []TraitPoints{{Trait: "m4b", Points: 15}, {Trait: "unabridged", Points: 10}, {Trait: "dual_form", Points: -5}},
		MustHave:         []string{},
		Never:            []string{"sample", "executable", "password_protected"},
		MinPoints:        -10,
		SizeLimits:       map[string]SizeLimit{},
		Protocol:         ProtocolRule{Prefer: "either"},
		Language:         LanguageRule{Wanted: []string{}, OriginalOK: true},
		Order:            "quality_then_points",
		UpgradeMinPoints: 10,
		ProperPolicy:     ProperPolicy{Mode: "take_any"},
	}
}

// RulesLadderKey names which ladder a Pick rules body belongs to ("video",
// "music", "ebook", or "audiobook").
func RulesLadderKey(b PickRulesBody) string {
	switch {
	case IsMusicRules(b):
		return "music"
	case IsEbookRules(b):
		return BookEbook
	case IsAudiobookRules(b):
		return BookAudiobook
	default:
		return "video"
	}
}

// BookStepForFile returns the quality step of a placed book file from its
// format ("ebook" or "audiobook"), file type ("epub", "mp3", "m4b", "flac", ...)
// and audio bitrate in bits per second (0 when unknown).
func BookStepForFile(format, fileType, codec string, bitrateBps int) string {
	ft := strings.ToLower(strings.TrimPrefix(fileType, "."))
	c := strings.ToLower(codec)
	if format == BookEbook {
		switch ft {
		case "epub", "kepub":
			return "epub"
		case "azw3", "azw", "kfx":
			return "azw3"
		case "mobi", "prc":
			return "mobi"
		case "pdf":
			return "pdf"
		default:
			return ""
		}
	}
	if ft == "flac" || c == "flac" || c == "alac" {
		return "audio_lossless"
	}
	kbps := bitrateBps / 1000
	switch {
	case kbps >= 128:
		return "audio_high"
	case kbps >= 64:
		return "audio_mid"
	case kbps > 0:
		return "audio_low"
	case ft == "m4b":
		return "audio_mid"
	default:
		return "audio_mid"
	}
}

// BookStepRank returns the position of step in b.Steps (higher is better, -1 if absent).
func BookStepRank(step string, b PickRulesBody) int {
	for i, s := range b.Steps {
		if s.Quality == step {
			return i
		}
	}
	return -1
}

// BookStepAllowedRank returns the position of step in b.Steps when it is
// allowed (higher is better), or -1 if absent or disallowed.
func BookStepAllowedRank(step string, b PickRulesBody) int {
	for i, s := range b.Steps {
		if s.Quality == step && s.Allowed {
			return i
		}
	}
	return -1
}

// BookGoodEnough reports whether step meets or beats b.GoodEnoughAt.
func BookGoodEnough(step string, b PickRulesBody) bool {
	if b.GoodEnoughAt == "" {
		return true
	}
	r := BookStepRank(step, b)
	want := BookStepRank(b.GoodEnoughAt, b)
	if r < 0 || want < 0 {
		return true
	}
	return r >= want
}
