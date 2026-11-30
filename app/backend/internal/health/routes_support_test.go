package health

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

func bundleFiles(t *testing.T, h *AppHandlers, query ...string) (*httptest.ResponseRecorder, map[string]string) {
	t.Helper()
	mux := http.NewServeMux()
	h.Routes(mux)
	rec := httptest.NewRecorder()
	target := "/api/v1/support/bundle"
	if len(query) > 0 {
		target += query[0]
	}
	mux.ServeHTTP(rec, httptest.NewRequest("GET", target, nil))
	if rec.Code != 200 {
		t.Fatalf("bundle: %d %s", rec.Code, rec.Body)
	}
	b := rec.Body.Bytes()
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(rc)
		rc.Close()
		out[f.Name] = string(body)
	}
	return rec, out
}

func TestSupportBundleWithoutLog(t *testing.T) {
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	rec, files := bundleFiles(t, &AppHandlers{Store: s, Version: "t",
		HealthView: func(context.Context) any { return map[string]string{"a": "ok"} }})
	if rec.Header().Get("Content-Type") != "application/zip" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("headers %v", rec.Header())
	}
	if !strings.Contains(files["log.txt"], "keeps no log file") {
		t.Fatalf("log.txt %q", files["log.txt"])
	}
	if !strings.Contains(files["health.json"], `"a": "ok"`) || files["about.json"] == "" || files["doctor.txt"] == "" {
		t.Fatalf("files %v", files)
	}
	// A bundle with no health view still downloads.
	_, files = bundleFiles(t, &AppHandlers{Store: s, Version: "t"})
	if _, ok := files["log.txt"]; !ok {
		t.Fatalf("files %v", files)
	}
}

func TestPrivateSupportBundle(t *testing.T) {
	dir := t.TempDir()
	s, err := database.Open(dir, database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	_, files := bundleFiles(t, &AppHandlers{Store: s, Version: "alice@example.com",
		HealthView: func(context.Context) any {
			t.Fatal("privacy export must not collect arbitrary health data")
			return nil
		},
	}, "?privacy=true")
	if len(files) != 2 || files["README.txt"] == "" {
		t.Fatalf("unexpected files: %v", files)
	}
	var data map[string]json.RawMessage
	if err := json.Unmarshal([]byte(files["diagnostics.json"]), &data); err != nil {
		t.Fatal(err)
	}
	if len(data) != 4 || data["go"] == nil || data["os"] == nil || data["migration"] == nil || data["doctor"] == nil {
		t.Fatalf("unexpected fields: %v", data)
	}
	for name, body := range files {
		if strings.Contains(body, "alice@example.com") || strings.Contains(body, dir) {
			t.Fatalf("personal data in %s", name)
		}
	}
}

func TestPrivateDiagnosticsDropsFreeText(t *testing.T) {
	private := "alice@example.com /home/alice https://private.example 192.0.2.1"
	rep := Report{Checks: []Check{
		{Section: private, Status: StatusFail, Text: private, Fix: private},
		{Status: StatusOK}, {Status: StatusWarn}, {Status: Status(private)},
	}}
	body, err := json.Marshal(privateDiagnostics(rep, 42))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), private) {
		t.Fatalf("leaked report data: %s", body)
	}
	var data struct {
		Migration int
		Doctor    map[Status]int
	}
	if err := json.Unmarshal(body, &data); err != nil {
		t.Fatal(err)
	}
	if data.Migration != 42 || len(data.Doctor) != 3 || data.Doctor[StatusOK] != 1 || data.Doctor[StatusWarn] != 1 || data.Doctor[StatusFail] != 1 {
		t.Fatalf("unexpected diagnostics: %s", body)
	}
}
