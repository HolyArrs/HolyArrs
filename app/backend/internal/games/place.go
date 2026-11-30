package games

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// Ways files reach the Games folder.
const (
	PlaceLink = "link" // a hard link where the disk allows, else a copy
	PlaceCopy = "copy"
	PlaceMove = "move"
)

// safeName makes a name fit for a folder on any disk: no slashes or other
// marks Windows refuses, no control letters, no dots or spaces at the ends.
func safeName(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r):
			return -1
		case strings.ContainsRune(`/\:*?"<>|`, r):
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	s = strings.Trim(s, ". ")
	if r := []rune(s); len(r) > 150 {
		s = strings.TrimRight(string(r[:150]), ". ")
	}
	if s == "" {
		s = "Game"
	}
	return s
}

// place puts the files of src (one file or a folder) into dest: by hard
// link where the disk allows (falling back to a copy), by copy, or by move.
// A folder's own files and folders go straight into dest. Links inside src
// are never followed. A file already in dest with the same size is left;
// one with another size is an error, so nothing is overwritten. It answers
// how many files dest got.
func place(src, dest, mode string) (int, error) {
	fi, err := os.Lstat(src)
	if err != nil {
		return 0, fmt.Errorf("the finished files are not there: %w", err)
	}
	if err := os.MkdirAll(dest, 0o775); err != nil {
		return 0, err
	}
	if fi.Mode().IsRegular() {
		return 1, placeFile(src, filepath.Join(dest, filepath.Base(src)), fi, mode)
	}
	if !fi.IsDir() {
		return 0, errors.New("the finished download is neither a file nor a folder")
	}
	n := 0
	err = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil || rel == "." {
			return err
		}
		to := filepath.Join(dest, rel)
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			return nil
		case d.IsDir():
			return os.MkdirAll(to, 0o775)
		case !d.Type().IsRegular():
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if err := placeFile(p, to, info, mode); err != nil {
			return err
		}
		n++
		return nil
	})
	if err != nil {
		return n, err
	}
	if mode == PlaceMove {
		// Only empty folders are left of a moved download.
		_ = removeEmpty(src)
	}
	return n, nil
}

func placeFile(from, to string, fi fs.FileInfo, mode string) error {
	if have, err := os.Stat(to); err == nil {
		if have.Size() == fi.Size() {
			return nil
		}
		return fmt.Errorf("%s is already there with another size", to)
	}
	switch mode {
	case PlaceMove:
		if err := os.Rename(from, to); err == nil {
			return nil
		}
		if err := copyFile(from, to, fi); err != nil {
			return err
		}
		return os.Remove(from)
	case PlaceLink:
		if err := os.Link(from, to); err == nil {
			return nil
		}
	}
	return copyFile(from, to, fi)
}

// copyFile copies through a temporary name, so a cut-off copy never looks
// finished.
func copyFile(from, to string, fi fs.FileInfo) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := to + ".holyarrs-part"
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o664)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	_ = os.Chtimes(tmp, fi.ModTime(), fi.ModTime())
	return os.Rename(tmp, to)
}

// removeEmpty removes dir and the folders under it that hold nothing.
func removeEmpty(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			_ = removeEmpty(filepath.Join(dir, e.Name()))
		}
	}
	return os.Remove(dir) // fails, and stays, while it holds anything
}
