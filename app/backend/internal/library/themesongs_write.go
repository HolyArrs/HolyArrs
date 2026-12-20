package library

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
)

// themeFileName is where media servers and players look for a title's theme.
const themeFileName = "theme.mp3"

const themeMinSize = 2 << 10

var (
	// errThemePresent says the folder already has a theme file, which is
	// never replaced.
	errThemePresent = errors.New("a theme.mp3 is already in this folder")
	// errNotMP3 says a file is not MP3 audio (often an HTML error page).
	errNotMP3 = errors.New("not MP3 audio")
	// errThemeFolder says the title's folder may not be written in now.
	errThemeFolder = errors.New("HolyArrs may not write in this title's folder")
)

// checkMP3 says b is an MP3 file of a size a theme song can be: an optional
// ID3 tag, then three MPEG audio Layer III frames in a row.
func checkMP3(b []byte) error {
	if len(b) < themeMinSize {
		return errors.Join(errNotMP3, errors.New("the file is too small"))
	}
	if len(b) > themeAudioLimit {
		return errors.Join(errNotMP3, errThemeTooBig)
	}
	at := 0
	if len(b) >= 10 && string(b[:3]) == "ID3" {
		size := int(b[6]&0x7f)<<21 | int(b[7]&0x7f)<<14 | int(b[8]&0x7f)<<7 | int(b[9]&0x7f)
		at = 10 + size
		if b[5]&0x10 != 0 {
			at += 10 // a footer
		}
	}
	// Some encoders pad after the tag; the audio starts within a few KiB.
	for end := min(len(b)-4, at+4096); at < end; at++ {
		if framesFrom(b, at, 3) {
			return nil
		}
	}
	return errNotMP3
}

// framesFrom says n Layer III frames follow each other from at.
func framesFrom(b []byte, at, n int) bool {
	for i := 0; i < n; i++ {
		size := mp3Frame(b[at:])
		if size == 0 {
			return false
		}
		at += size
		// Every frame counted must be whole: a file cut inside its last
		// checked frame is not taken.
		if at > len(b) || i < n-1 && at+4 > len(b) {
			return false
		}
	}
	return true
}

var (
	mp3Rates1 = [16]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}
	mp3Rates2 = [16]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}
	mp3Hz     = [3]int{44100, 48000, 32000}
)

// mp3Frame answers the length of the Layer III frame at the start of h, 0
// when none starts there.
func mp3Frame(h []byte) int {
	if len(h) < 4 || h[0] != 0xff || h[1]&0xe0 != 0xe0 {
		return 0
	}
	version := (h[1] >> 3) & 3 // 0: MPEG 2.5, 2: MPEG 2, 3: MPEG 1
	layer := (h[1] >> 1) & 3   // 1: Layer III
	rate := int(h[2] >> 4)
	hz := int((h[2] >> 2) & 3)
	pad := int((h[2] >> 1) & 1)
	if version == 1 || layer != 1 || rate == 0 || rate == 15 || hz == 3 {
		return 0
	}
	sample := mp3Hz[hz]
	if version == 3 {
		return 144*mp3Rates1[rate]*1000/sample + pad
	}
	if version == 2 {
		sample /= 2
	} else {
		sample /= 4
	}
	return 72*mp3Rates2[rate]*1000/sample + pad
}

// themeIn answers the theme file already in dir, "" for none. Any case of
// the name counts: a server on a case-blind disk reads it as the same file.
func themeIn(dir string) string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range ents {
		if strings.EqualFold(e.Name(), themeFileName) {
			return filepath.Join(dir, e.Name())
		}
	}
	return ""
}

// safeThemeDir says dir is a real folder of its own (no link) inside root.
func safeThemeDir(root, dir string) bool {
	// Only a clean absolute folder strictly below the Library folder: a
	// theme in the Library folder itself would belong to every title in it,
	// and a path with dots or doubled slashes may not be the folder recorded.
	if root == "" || dir == "" || !filepath.IsAbs(root) || !filepath.IsAbs(dir) || filepath.Clean(root) != root || filepath.Clean(dir) != dir {
		return false
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	fi, err := os.Lstat(dir)
	return err == nil && fi.IsDir() && importer.InsideReal(root, dir)
}

// publishTheme writes body as dir's theme.mp3 without ever replacing a file
// that is there, even one that turns up while it writes: the audio goes to
// a hidden file first and is then linked in under the name, which fails
// when the name is taken. Where links do not work the name is made with an
// exclusive create. Nothing is left behind on failure.
func publishTheme(root, dir string, body []byte) (string, error) {
	if !safeThemeDir(root, dir) {
		return "", errThemeFolder
	}
	if p := themeIn(dir); p != "" {
		return p, errThemePresent
	}
	final := filepath.Join(dir, themeFileName)
	tmp, err := createPart(dir)
	if err != nil {
		return "", err
	}
	part := tmp.Name()
	defer os.Remove(part)
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	// The folder may have been swapped for a link while the file was written.
	if !safeThemeDir(root, dir) {
		return "", errThemeFolder
	}
	err = os.Link(part, final)
	switch {
	case err == nil:
		return final, nil
	case errors.Is(err, fs.ErrExist):
		return final, errThemePresent
	}
	return final, createTheme(final, body)
}

// createPart makes the hidden file the audio is written to first. It is
// made 0666 less the umask, as imported files are (os.CreateTemp makes
// 0600), so a media server running as another user can read the theme.
func createPart(dir string) (*os.File, error) {
	for i := 0; ; i++ {
		var b [8]byte
		if _, err := rand.Read(b[:]); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(filepath.Join(dir, ".theme-"+hex.EncodeToString(b[:])+".part"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
		if errors.Is(err, fs.ErrExist) && i < 10 {
			continue
		}
		return f, err
	}
}

// createTheme makes path with an exclusive create, for disks without hard
// links. A partly written file of its own is removed again.
func createTheme(path string, body []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if errors.Is(err, fs.ErrExist) {
		return errThemePresent
	}
	if err != nil {
		return err
	}
	_, werr := f.Write(body)
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		_ = os.Remove(path)
		return err
	}
	return nil
}
