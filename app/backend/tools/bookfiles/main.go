// Command holyarrs-bookfiles writes made-up book files for tests: epub, pdf,
// mobi, azw3, m4b and mp3, in folders as they come from the world.
//
//	holyarrs-bookfiles <folder> [set ...]
//
// Each set goes in a folder with its name. Without a set it writes them all.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/books/bookfiles"
)

func main() {
	if len(os.Args) < 2 || strings.HasPrefix(os.Args[1], "-") {
		fmt.Fprintf(os.Stderr, "usage: holyarrs-bookfiles <folder> [set ...]\nsets: %s\n", strings.Join(bookfiles.Sets(), " "))
		os.Exit(2)
	}
	names := os.Args[2:]
	if len(names) == 0 {
		names = bookfiles.Sets()
	}
	for _, name := range names {
		files := bookfiles.Set(name)
		if files == nil {
			fmt.Fprintf(os.Stderr, "no set %q; there are: %s\n", name, strings.Join(bookfiles.Sets(), " "))
			os.Exit(2)
		}
		if err := bookfiles.Write(filepath.Join(os.Args[1], name), files); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}
