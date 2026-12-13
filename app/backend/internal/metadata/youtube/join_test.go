package youtube

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The fixtures are made by ffmpeg from test patterns, in the fragmented
// form YouTube sends.
func TestJoin(t *testing.T) {
	out := filepath.Join(t.TempDir(), "joined.mp4")
	if err := Join("testdata/picture.mp4", "testdata/sound.mp4", out); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	top, err := boxes(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(top) != 3 || top[0].kind != "ftyp" || top[1].kind != "moov" || top[2].kind != "mdat" {
		t.Fatalf("boxes = %v", top)
	}
	var total int
	for _, path := range []string{"testdata/picture.mp4", "testdata/sound.mp4"} {
		src, _ := os.ReadFile(path)
		list, _ := boxes(src)
		for _, x := range list {
			if x.kind == "mdat" {
				total += len(x.body)
				if !bytes.Contains(b, x.body[:min(64, len(x.body))]) {
					t.Errorf("samples of %s missing", path)
				}
			}
		}
	}
	if len(top[2].body) != total {
		t.Errorf("mdat is %d bytes, the sources hold %d", len(top[2].body), total)
	}
	// Where ffmpeg is at hand, it decodes the result without a complaint.
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return
	}
	msg, err := exec.Command(ffmpeg, "-v", "error", "-xerror", "-i", out, "-f", "null", "-").CombinedOutput()
	if err != nil || len(msg) > 0 {
		t.Fatalf("ffmpeg: %v\n%s", err, msg)
	}
}

func TestJoinRefusesOtherFiles(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad.mp4")
	for _, body := range []string{"", "<html>no</html>", "\x00\x00\x00\x08moof", "\xff\xff\xff\xffmoov1234"} {
		if err := os.WriteFile(bad, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := Join(bad, "testdata/sound.mp4", bad+".out"); err == nil {
			t.Errorf("%q joined", body)
		}
	}
}

func TestFetchInPieces(t *testing.T) {
	want := bytes.Repeat([]byte("abcdefgh"), pieceSize/4+3)
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		http.ServeContent(w, r, "x.mp4", time.Time{}, bytes.NewReader(want))
	}))
	defer srv.Close()
	for _, size := range []int64{0, int64(len(want))} {
		var got bytes.Buffer
		if err := Fetch(context.Background(), srv.Client(), srv.URL, size, &got); err != nil || !bytes.Equal(got.Bytes(), want) {
			t.Fatalf("size %d: %v, %d bytes", size, err, got.Len())
		}
	}
	if calls != 6 {
		t.Errorf("calls = %d", calls)
	}
	var got bytes.Buffer
	if err := Fetch(context.Background(), srv.Client(), srv.URL, int64(len(want))+10, &got); err != nil {
		// The server's own total wins over YouTube's named length.
		t.Fatal(err)
	}
	srv.Close()
	err := Fetch(context.Background(), srv.Client(), srv.URL+"/?sig=secret", 0, &got)
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("err = %v", err)
	}
}
