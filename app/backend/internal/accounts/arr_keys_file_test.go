package accounts

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// fileArrKey is a key of the shape old_app_keys takes.
func fileArrKey() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func arrKeyView(t *testing.T, f *fixture, side string) *ArrKeyView {
	t.Helper()
	list, err := f.a.ArrKeys(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for i := range list {
		if list[i].Side == side {
			return &list[i]
		}
	}
	return nil
}

func arrEvents(t *testing.T, f *fixture) int {
	t.Helper()
	var n int
	if err := f.s.ReadEvents().QueryRow("SELECT count(*) FROM events WHERE summary LIKE '%set from the config file%'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestFileArrKeysAreSetAndKept(t *testing.T) {
	f := setup(t, Options{})
	setupOwner(t, f, client(t))
	ctx := context.Background()
	son, rad := fileArrKey(), fileArrKey()
	if err := f.a.ApplyFileArrKeys(ctx, map[string]string{"sonarr": son, "radarr": rad}); err != nil {
		t.Fatal(err)
	}
	who, ok := f.a.checkArrKey(ctx, "sonarr", son)
	if !ok || who.Role != "owner" {
		t.Fatalf("sonarr key: %v %+v", ok, who)
	}
	if _, ok := f.a.checkArrKey(ctx, "radarr", rad); !ok {
		t.Fatal("radarr key refused")
	}
	if _, ok := f.a.checkArrKey(ctx, "radarr", son); ok {
		t.Fatal("a side's key works on another side")
	}
	v := arrKeyView(t, f, "sonarr")
	if v == nil || !v.FromFile || v.Hint != "…"+son[28:] || !v.OwnerOK {
		t.Fatalf("card: %+v", v)
	}
	if arrKeyView(t, f, "lidarr") != nil {
		t.Fatal("a side left out got a key")
	}
	events := arrEvents(t, f)
	if events != 2 {
		t.Fatalf("%d events for two keys", events)
	}
	// The same file again changes nothing, not even the made time.
	f.clock.add(3600e9)
	if err := f.a.ApplyFileArrKeys(ctx, map[string]string{"sonarr": son, "radarr": rad}); err != nil {
		t.Fatal(err)
	}
	if again := arrKeyView(t, f, "sonarr"); again.CreatedAt != v.CreatedAt || arrEvents(t, f) != events {
		t.Fatalf("a start with the same file changed the key: %+v, %d events", again, arrEvents(t, f))
	}
	// A side left out of the file keeps its key.
	if err := f.a.ApplyFileArrKeys(ctx, map[string]string{"radarr": rad}); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.a.checkArrKey(ctx, "sonarr", son); !ok {
		t.Fatal("a side left out lost its key")
	}
}

func TestFileArrKeyNewValueReplacesTheOld(t *testing.T) {
	f := setup(t, Options{})
	setupOwner(t, f, client(t))
	ctx := context.Background()
	r, _ := ownerReq(t, f)
	made, err := f.a.MakeArrKey(r, "sonarr")
	if err != nil {
		t.Fatal(err)
	}
	// The file wins over a key made with the button.
	k1 := fileArrKey()
	if err := f.a.ApplyFileArrKeys(ctx, map[string]string{"sonarr": k1}); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.a.checkArrKey(ctx, "sonarr", made); ok {
		t.Fatal("the key made in the app still works")
	}
	k2 := fileArrKey()
	if err := f.a.ApplyFileArrKeys(ctx, map[string]string{"sonarr": k2}); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.a.checkArrKey(ctx, "sonarr", k1); ok {
		t.Fatal("the file's older key still works")
	}
	if _, ok := f.a.checkArrKey(ctx, "sonarr", k2); !ok {
		t.Fatal("the file's new key is refused")
	}
	// A change in the file is not a removal: the older key may come back.
	if err := f.a.ApplyFileArrKeys(ctx, map[string]string{"sonarr": k1}); err != nil {
		t.Fatalf("a key the file replaced: %v", err)
	}
	if list, err := revokedList(ctx, f.s.Read(), arrRevokedSetting, errArrRevokedUnreadable); err != nil || len(list) != 0 {
		t.Fatalf("%d removed keys listed (%v)", len(list), err)
	}
}

// Two sides may swap their keys in the file; a key that a side the file
// leaves out still holds cannot move, and the refusal names that side.
func TestFileArrKeysSwapAndMove(t *testing.T) {
	f := setup(t, Options{})
	setupOwner(t, f, client(t))
	ctx := context.Background()
	a, b := fileArrKey(), fileArrKey()
	if err := f.a.ApplyFileArrKeys(ctx, map[string]string{"sonarr": a, "radarr": b}); err != nil {
		t.Fatal(err)
	}
	if err := f.a.ApplyFileArrKeys(ctx, map[string]string{"sonarr": b, "radarr": a}); err != nil {
		t.Fatalf("swap: %v", err)
	}
	if _, ok := f.a.checkArrKey(ctx, "sonarr", b); !ok {
		t.Fatal("sonarr did not get the radarr key")
	}
	if _, ok := f.a.checkArrKey(ctx, "radarr", a); !ok {
		t.Fatal("radarr did not get the sonarr key")
	}
	// radarr is left out, so it keeps a; lidarr cannot take it.
	err := f.a.ApplyFileArrKeys(ctx, map[string]string{"sonarr": b, "lidarr": a})
	var es *EnvSetupError
	if !errors.Is(err, errArrKeyElsewhere) || !errors.As(err, &es) || !strings.Contains(es.Public, "old_app_keys.lidarr") ||
		!strings.Contains(es.Public, "old_app_keys.radarr") || strings.Contains(err.Error(), "made in HolyArrs") {
		t.Fatalf("move: %v", err)
	}
	if arrKeyView(t, f, "lidarr") != nil {
		t.Fatal("a refused move gave lidarr a key")
	}
}

// A key removed or replaced in the app stops the next start, as the file's
// API key does, and never comes back on its own.
func TestFileArrKeyRemovedInTheAppStaysRemoved(t *testing.T) {
	for _, how := range []string{"remove", "new key"} {
		t.Run(how, func(t *testing.T) {
			f := setup(t, Options{})
			setupOwner(t, f, client(t))
			ctx := context.Background()
			r, _ := ownerReq(t, f)
			son, rad := fileArrKey(), fileArrKey()
			if err := f.a.ApplyFileArrKeys(ctx, map[string]string{"sonarr": son, "radarr": rad}); err != nil {
				t.Fatal(err)
			}
			if how == "remove" {
				if ok, err := f.a.DeleteArrKey(r, "sonarr"); !ok || err != nil {
					t.Fatalf("delete: %v %v", ok, err)
				}
			} else if _, err := f.a.MakeArrKey(r, "sonarr"); err != nil {
				t.Fatal(err)
			}
			rad2 := fileArrKey()
			err := f.a.ApplyFileArrKeys(ctx, map[string]string{"sonarr": son, "radarr": rad2})
			var es *EnvSetupError
			if !errors.Is(err, errArrKeyRevoked) || !errors.As(err, &es) || !strings.Contains(es.Public, "old_app_keys.sonarr") ||
				strings.Contains(err.Error(), son) {
				t.Fatalf("removed key: %v", err)
			}
			if _, ok := f.a.checkArrKey(ctx, "sonarr", son); ok {
				t.Fatal("the removed key came back")
			}
			// One write: the radarr side did not move either.
			if _, ok := f.a.checkArrKey(ctx, "radarr", rad); !ok {
				t.Fatal("a refused start changed another side")
			}
			fresh := fileArrKey()
			if err := f.a.ApplyFileArrKeys(ctx, map[string]string{"sonarr": fresh}); err != nil {
				t.Fatal(err)
			}
			if _, ok := f.a.checkArrKey(ctx, "sonarr", fresh); !ok {
				t.Fatal("the new key is refused")
			}
			if err := f.a.ApplyFileArrKeys(ctx, map[string]string{"sonarr": son}); !errors.Is(err, errArrKeyRevoked) {
				t.Fatalf("the removed key, later: %v", err)
			}
			if _, ok := f.a.checkArrKey(ctx, "sonarr", fresh); !ok {
				t.Fatal("refusing the removed key took the new one away")
			}
		})
	}
}

// A key made with the button is not listed when removed: only the file's are.
func TestArrKeyMadeInTheAppIsNotListedWhenRemoved(t *testing.T) {
	f := setup(t, Options{})
	setupOwner(t, f, client(t))
	ctx := context.Background()
	r, _ := ownerReq(t, f)
	if _, err := f.a.MakeArrKey(r, "radarr"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.a.MakeArrKey(r, "radarr"); err != nil {
		t.Fatal(err)
	}
	if ok, err := f.a.DeleteArrKey(r, "radarr"); !ok || err != nil {
		t.Fatalf("delete: %v %v", ok, err)
	}
	if list, err := revokedList(ctx, f.s.Read(), arrRevokedSetting, errArrRevokedUnreadable); err != nil || len(list) != 0 {
		t.Fatalf("%d removed keys listed (%v)", len(list), err)
	}
	if v := arrKeyView(t, f, "radarr"); v != nil {
		t.Fatalf("still listed: %+v", v)
	}
}

// A key made with the button belongs to whoever made it.
func TestFileArrKeyRefusesAKeyMadeInTheApp(t *testing.T) {
	f := setup(t, Options{})
	setupOwner(t, f, client(t))
	ctx := context.Background()
	r, _ := ownerReq(t, f)
	made, err := f.a.MakeArrKey(r, "sonarr")
	if err != nil {
		t.Fatal(err)
	}
	for _, side := range []string{"sonarr", "radarr"} {
		err := f.a.ApplyFileArrKeys(ctx, map[string]string{side: made})
		var es *EnvSetupError
		if !errors.Is(err, errArrKeyTaken) || !errors.As(err, &es) || !strings.Contains(err.Error(), "old_app_keys."+side) {
			t.Fatalf("%s: %v", side, err)
		}
	}
	if v := arrKeyView(t, f, "sonarr"); v == nil || v.FromFile {
		t.Fatalf("the made key changed: %+v", v)
	}
	if arrKeyView(t, f, "radarr") != nil {
		t.Fatal("the radarr side got the sonarr key")
	}
}

func TestFileArrKeysNeedAnOwner(t *testing.T) {
	f := setup(t, Options{})
	err := f.a.ApplyFileArrKeys(context.Background(), map[string]string{"sonarr": fileArrKey()})
	var es *EnvSetupError
	if !errors.As(err, &es) || !strings.Contains(err.Error(), "no owner") {
		t.Fatalf("no owner: %v", err)
	}
}

// An unreadable list of removed keys stops the start and the removal, rather
// than risk letting a removed key back in.
func TestFileArrKeyRevokedListFailsClosed(t *testing.T) {
	f := setup(t, Options{})
	setupOwner(t, f, client(t))
	ctx := context.Background()
	r, _ := ownerReq(t, f)
	k := fileArrKey()
	if err := f.a.ApplyFileArrKeys(ctx, map[string]string{"sonarr": k}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Write(ctx, func(tx *sql.Tx) error {
		return database.PutSetting(tx, settingsGroup, arrRevokedSetting, "not a list", domain.System, f.clock.now())
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.a.ApplyFileArrKeys(ctx, map[string]string{"sonarr": k}); !errors.Is(err, errArrRevokedUnreadable) || !strings.Contains(err.Error(), arrRevokedSetting) {
		t.Fatalf("corrupt list: %v", err)
	}
	if ok, err := f.a.DeleteArrKey(r, "sonarr"); ok || err == nil {
		t.Fatalf("delete with a corrupt list: %v %v", ok, err)
	}
	if _, err := f.a.MakeArrKey(r, "sonarr"); err == nil {
		t.Fatal("a new key replaced the file's with a corrupt list")
	}
	if _, ok := f.a.checkArrKey(ctx, "sonarr", k); !ok {
		t.Fatal("the key went although its removal could not be recorded")
	}
	// The other list is its own: the API key from the file is not affected.
	if v := database.SettingOr(ctx, f.s.Read(), settingsGroup, keyRevokedSetting, ""); v != "" {
		t.Fatalf("the API key list was written: %q", v)
	}
}

func TestArrKeyProblem(t *testing.T) {
	for _, k := range []string{
		"",
		"0123456789abcdef0123456789abcde",   // 31
		"0123456789abcdef0123456789abcdef0", // 33
		"0123456789ABCDEF0123456789ABCDEF",  // capitals
		"0123456789abcdef0123456789abcdeg",  // not hex
		"0123456789abcdef0123456789abcdef",  // repeats
		"deadbeefdeadbeefdeadbeefdeadbeef",  // repeats
		"00000000000000000000000000000001",  // few characters
		"abcdefabcdefabcdefabcdefabcdefab",  // letters only
		"1234123412341234123412341234123x",  // not hex
		"01234554321001234554321001234500",  // six characters
		" 0f3a9c7e1b2d4f6a8c0e2b4d6f8a1c3e", // space
	} {
		if ArrKeyProblem(k) == "" {
			t.Errorf("%q was taken", k)
		}
	}
	msg := ArrKeyProblem("x")
	if !strings.Contains(msg, "32 characters from 0-9 and a-f") || !strings.Contains(msg, ArrKeyRecipe) {
		t.Errorf("message: %s", msg)
	}
	// Keys the app makes, and the recipe's, are taken.
	for range 10000 {
		if k := fileArrKey(); ArrKeyProblem(k) != "" {
			t.Fatalf("a random key was refused: %s", k)
		}
	}
	f := setup(t, Options{})
	setupOwner(t, f, client(t))
	r, _ := ownerReq(t, f)
	for range 50 {
		k, err := f.a.MakeArrKey(r, "lidarr")
		if err != nil || ArrKeyProblem(k) != "" {
			t.Fatalf("a made key was refused: %s %v", k, err)
		}
	}
	if path, err := exec.LookPath("openssl"); err == nil {
		out, err := exec.Command(path, strings.Fields(ArrKeyRecipe)[1:]...).Output()
		if k := strings.TrimSpace(string(out)); err != nil || ArrKeyProblem(k) != "" {
			t.Fatalf("the recipe's key was refused: %q %v", k, err)
		}
	}
}
