package sources

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// feedCategories lists the category numbers in a saved Usenet rss address.
// The part after the ? is a secret as a whole, so this hands out numbers only,
// and nothing at all when the secret cannot be read: the Source still shows.
func feedCategories(ctx context.Context, src domain.Source, sec SecretReader) []int {
	if src.Format != "rss" || src.Protocol != "usenet" || src.SecretRef == nil || sec == nil {
		return nil
	}
	query, err := sec.Get(ctx, *src.SecretRef)
	if err != nil {
		return nil
	}
	return categoriesIn(src.URL, query)
}

// categoriesIn reads the category numbers out of the query of a feed address.
// Newznab feeds name them in t or cat. Newer sites have /rss/category?id=, and
// id is read on that path only, because elsewhere it can be the person's own.
func categoriesIn(base, query string) []int {
	params := []string{"t", "cat"}
	if strings.HasSuffix(strings.TrimRight(base, "/"), "/rss/category") {
		params = append(params, "id")
	}
	// The error quotes the query, key included, so it goes nowhere. What did parse is still used.
	values, _ := url.ParseQuery(query)
	var out []int
	for _, p := range params {
		for _, v := range values[p] {
			for _, n := range categoryList(v) {
				if !slices.Contains(out, n) {
					out = append(out, n)
				}
			}
		}
	}
	return out
}

// categoryList reads "5040,5045". One part that is no category number drops
// the whole value, because it may then be a key that only starts like a list.
func categoryList(value string) []int {
	var out []int
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		n, err := strconv.Atoi(part)
		// Atoi also takes +5040 and 05040, which no site writes.
		if err != nil || strconv.Itoa(n) != part || !isCategory(n) {
			return nil
		}
		out = append(out, n)
	}
	return out
}

// isCategory says whether n is in the ranges Newznab uses: 1000 to 8999 is
// the shared list and six digits are a site's own. Longer numbers are keys.
func isCategory(n int) bool {
	return n >= 1000 && n <= 8999 || n >= 100000 && n <= 999999
}
