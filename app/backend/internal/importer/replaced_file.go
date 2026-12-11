package importer

import (
	"context"
	"os"
	"path/filepath"
)

// ReplacedFile describes a Library file right before an upgrade moved or
// deleted it, so its seeding torrents (including cross-seeds and adopted
// files) can be matched by inode or size even after removal.
type ReplacedFile struct {
	Root    string
	Rel     string
	TitleID int64
	Size    int64
	Info    os.FileInfo
}

func statInRoot(root, rel string) os.FileInfo {
	if root == "" || rel == "" {
		return nil
	}
	clean := filepath.FromSlash(rel)
	if !filepath.IsLocal(clean) {
		return nil
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil
	}
	defer r.Close()
	fi, err := r.Stat(clean)
	if err != nil {
		return nil
	}
	return fi
}

func statHeldOrRel(root, absHeld, rel string) os.FileInfo {
	if absHeld != "" {
		if rp, err := filepath.Rel(root, absHeld); err == nil {
			if fi := statInRoot(root, filepath.ToSlash(rp)); fi != nil {
				return fi
			}
		}
	}
	return statInRoot(root, rel)
}

func (im *Importer) notifyReplaced(ctx context.Context, files []ReplacedFile) {
	if len(files) == 0 {
		return
	}
	if im.OnReplacedFiles != nil {
		im.OnReplacedFiles(ctx, files)
	}
	if im.OnReplaced != nil {
		for _, f := range files {
			im.OnReplaced(ctx, f.Root, f.Rel)
		}
	}
}
