package accounts

import (
	"context"
	"testing"
	"time"
)

func TestLocalCallerCacheInvalidatesOnMainTag(t *testing.T) {
	ctx := context.Background()
	f := setup(t, Options{})
	c := client(t)
	csrf := setupOwner(t, f, c)

	who1, reason1, ok1 := f.a.localCaller(ctx)
	if !ok1 || reason1 != "" || who1.Role != "owner" {
		t.Fatalf("first localCaller: ok=%v reason=%q role=%q", ok1, reason1, who1.Role)
	}
	c1 := f.a.localCache.Load()
	if c1 == nil || !c1.ok || c1.tag != f.s.MainTag() {
		t.Fatalf("cache not populated: %+v", c1)
	}
	// Second call hits cache with identical tag.
	who2, _, ok2 := f.a.localCaller(ctx)
	if !ok2 || who2.UserID != who1.UserID {
		t.Fatalf("cached localCaller mismatch: %v %+v", ok2, who2)
	}
	if f.a.localCache.Load() != c1 {
		t.Fatal("expected cache pointer reuse when MainTag unchanged")
	}
	// Any main DB write advances MainTag and refreshes cache.
	resp, _ := call(t, c, "PUT", f.srv.URL+"/api/v1/auth/settings", `{"skip_login_local_network":true,"local_networks":["127.0.0.0/8"]}`, map[string]string{CSRFHeader: csrf})
	if resp.StatusCode != 200 {
		t.Fatalf("PUT settings: %d", resp.StatusCode)
	}
	who3, _, ok3 := f.a.localCaller(ctx)
	if !ok3 || who3.UserID != who1.UserID {
		t.Fatalf("refreshed localCaller mismatch: %v %+v", ok3, who3)
	}
	c2 := f.a.localCache.Load()
	if c2 == c1 {
		t.Fatal("expected cache refresh after MainTag change")
	}
	// Confirm expired entry is re-queried.
	f.a.localCache.Store(&localVisitorCache{tag: f.s.MainTag(), person: f.a.localPerson.Load(), expires: f.clock.now().Add(-time.Second), ok: false})
	if _, _, ok4 := f.a.localCaller(ctx); !ok4 {
		t.Fatal("expected expired cache entry to be re-queried")
	}
}
