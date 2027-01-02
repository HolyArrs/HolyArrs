package setup

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/parts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func (c *ConfigFile) readParts(value any) error {
	m, ok := value.(map[string]any)
	if !ok {
		return errors.New("parts holds part names with true or false")
	}
	for name, v := range m {
		if !parts.Valid(parts.Part(name)) {
			return fmt.Errorf("parts: unknown part %q", name)
		}
		b, ok := v.(bool)
		if !ok {
			return fmt.Errorf("parts.%s is true or false", name)
		}
		c.parts[name] = b
	}
	return nil
}

// checkSectionValues checks semantic values (including Books fields and
// switch-off isolation) so `holyarrs check-config` catches bad values before
// start-up.
func checkSectionValues(name, where string, body map[string]any) error {
	booksOn := startup.FeatureOn(startup.Books)
	switch name {
	case "library_folders":
		kind, _ := body["kind"].(string)
		if kind == "" {
			return fmt.Errorf("%s needs kind", where)
		}
		allowed := []string{"movie", "show", "music"}
		if booksOn {
			allowed = append(allowed, "book")
		}
		if !slices.Contains(allowed, kind) {
			return fmt.Errorf("%s: unknown kind %q (use %s)", where, kind, strings.Join(allowed, ", "))
		}
	case "pick_rules":
		raw, ok := body["kinds"]
		if !ok || raw == nil {
			return nil
		}
		list, ok := raw.([]any)
		if !ok {
			return fmt.Errorf("%s: kinds is a list", where)
		}
		var hasEbook, hasAudio, hasOther bool
		for _, item := range list {
			k, ok := item.(string)
			if !ok {
				return fmt.Errorf("%s: kinds holds text names", where)
			}
			switch k {
			case "movie", "show", "music":
				hasOther = true
			case mediafiles.BookEbook:
				if !booksOn {
					return fmt.Errorf("%s: unknown kind %q", where, k)
				}
				hasEbook = true
			case mediafiles.BookAudiobook:
				if !booksOn {
					return fmt.Errorf("%s: unknown kind %q", where, k)
				}
				hasAudio = true
			default:
				return fmt.Errorf("%s: unknown kind %q", where, k)
			}
		}
		if (hasEbook && (hasAudio || hasOther)) || (hasAudio && hasOther) {
			return fmt.Errorf("%s: ebook and audiobook Pick rules must each stand alone", where)
		}
	case "downloaders":
		if !booksOn {
			for _, k := range []string{"category_books", "category_after_import_books"} {
				if _, ok := body[k]; ok {
					return fmt.Errorf("%s: unknown key %q", where, k)
				}
			}
		}
	case "sources":
		if raw, ok := body["kinds"].([]any); ok {
			for _, item := range raw {
				k, ok := item.(string)
				if !ok {
					return fmt.Errorf("%s: kinds holds text names", where)
				}
				if k == "book" && !booksOn {
					return fmt.Errorf("%s: unknown kind %q", where, k)
				}
				if k != "movie" && k != "tv" && k != "music" && k != "book" {
					return fmt.Errorf("%s: unknown kind %q", where, k)
				}
			}
		}
		if cats, ok := body["categories"].(map[string]any); ok {
			for k, v := range cats {
				if (k == "book" || k == mediafiles.BookEbook || k == mediafiles.BookAudiobook) && !booksOn {
					return fmt.Errorf("%s: unknown category group %q", where, k)
				}
				if k == "book" || k == mediafiles.BookEbook || k == mediafiles.BookAudiobook {
					list, ok := v.([]any)
					if !ok {
						return fmt.Errorf("%s: categories.%s is a list of category numbers", where, k)
					}
					for _, n := range list {
						iv, ok := yamlInt(n)
						if !ok || iv <= 0 {
							return fmt.Errorf("%s: categories.%s holds positive category numbers", where, k)
						}
					}
				}
			}
		}
	}
	return nil
}

// checkSettingValues checks semantic setting values (including Books naming,
// asks and search settings) during ReadConfigFile / check-config.
func checkSettingValues(name, where string, body map[string]any) error {
	booksOn := startup.FeatureOn(startup.Books)
	switch name {
	case "naming":
		hasBook := false
		for k := range body {
			if strings.HasPrefix(k, "book_") {
				if !booksOn {
					return fmt.Errorf("%s: unknown key %q", where, k)
				}
				hasBook = true
			}
		}
		if hasBook {
			ns := mediafiles.NamingDefaults()
			b, err := json.Marshal(body)
			if err != nil {
				return fmt.Errorf("%s cannot be read", where)
			}
			if err := json.Unmarshal(b, &ns); err != nil {
				return fmt.Errorf("%s has a value of the wrong kind", where)
			}
			if err := ns.Validate(); err != nil {
				return fmt.Errorf("%s: %w", where, err)
			}
		}
	case "asks":
		for _, k := range []string{"books_per_week", "book_library_folder_id", "ebook_pick_rules_id", "audiobook_pick_rules_id"} {
			v, ok := body[k]
			if !ok {
				continue
			}
			if !booksOn {
				return fmt.Errorf("%s: unknown key %q", where, k)
			}
			if k == "books_per_week" {
				n, ok := yamlInt(v)
				if !ok || n < 0 || n > 1000 {
					return fmt.Errorf("%s.%s must be a whole number from 0 to 1000", where, k)
				}
				continue
			}
			if m, ok := v.(map[string]any); ok && isRef(m) {
				continue
			}
			if n, ok := yamlInt(v); !ok || n < 0 {
				return fmt.Errorf("%s.%s must be a non-negative id or folder/Pick rules reference", where, k)
			}
		}
	case "search":
		if v, ok := body["missing_search_books"]; ok {
			if !booksOn {
				return fmt.Errorf("%s: unknown key \"missing_search_books\"", where)
			}
			if _, ok := v.(bool); !ok {
				return fmt.Errorf("%s.missing_search_books is true or false", where)
			}
		}
	}
	return nil
}

func yamlInt(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case int64:
		return int(x), true
	case float64:
		if x == float64(int(x)) {
			return int(x), true
		}
	}
	return 0, false
}
