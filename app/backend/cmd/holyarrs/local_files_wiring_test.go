package main

import (
	"context"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

func TestSavedBannerUsesConfiguredPictureStore(t *testing.T) {
	const server = "https://metadata.example.test"
	const path = "/metadata/v1/img/show/123/banner.jpg"
	for _, tc := range []struct{ url, want string }{
		{server + path, server + path},
		{server + ".other.test" + path, ""},
		{server + "/other" + path, ""},
		{path, ""},
	} {
		get := savedBanner(func(context.Context, string, string) (metadata.ServerArt, error) {
			return metadata.ServerArt{Banner: tc.url}, nil
		}, server)
		if got, err := get(context.Background(), "show", "123"); err != nil || got != tc.want {
			t.Errorf("banner %q: got %q, %v, want %q", tc.url, got, err, tc.want)
		}
	}
}
