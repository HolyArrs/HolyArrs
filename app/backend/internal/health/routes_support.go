package health

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/logs"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// Extra masks for the support bundle, on top of the log's own masking:
// whole Authorization and API key headers, and key-like values after = or :.
var (
	bundleHeader = regexp.MustCompile(`(?i)\b((?:proxy-)?authorization|x-api-key|x-plex-token|cookie|set-cookie)("?\s*[:=]\s*)[^\r\n]*`)
	bundlePair   = regexp.MustCompile(`(?i)\b(api[-_ ]?key|apikey|token|access[-_ ]?token|refresh[-_ ]?token|password|passwd|passkey|secret)("?\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s"',;&]+)`)
)

// RedactBundle masks secrets in text once more, line by line, before it
// goes into the support bundle.
func RedactBundle(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		l = logs.RedactPatterns(l)
		l = bundleHeader.ReplaceAllString(l, "${1}${2}"+logs.Hidden)
		l = bundlePair.ReplaceAllStringFunc(l, func(m string) string {
			sm := bundlePair.FindStringSubmatch(m)
			if strings.Trim(sm[3], `"'`) == logs.Hidden {
				return m
			}
			return sm[1] + sm[2] + logs.Hidden
		})
		lines[i] = l
	}
	return strings.Join(lines, "\n")
}

type bundleFile struct{ name, body string }

// supportBundle is a zip to attach to a bug report: the newest log (masked,
// then masked again), the About view, the doctor report and the health data.
// Owner and admins only, like the log download.

func (h *AppHandlers) supportBundle(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("privacy") == "true" {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		rep := RunDoctor(ctx, DoctorOptions{Version: h.Version, ConfigDir: h.configDir(), DB: h.Store.Read(), SavePath: h.SavePath,
			FolderBudget: 10 * time.Second, NetTimeout: 5 * time.Second})
		migration, _ := h.Store.Version()
		body, _ := json.MarshalIndent(privateDiagnostics(rep, migration), "", "  ")
		writeSupportBundle(w, []bundleFile{
			{"diagnostics.json", string(body) + "\n"},
			{"README.txt", "Privacy export: only runtime details, database schema version and doctor result counts. Logs, paths, hostnames, addresses, account data, configured version labels and free-text reports are excluded.\n"},
		})
		return
	}

	logText := "this HolyArrs keeps no log file; read the program's output (docker logs)\n"
	if h.Log != nil {
		if h.Secrets != nil {
			if err := h.Log.Sync(r.Context(), h.Secrets); err != nil {
				webserver.Internal(w, "api", err)
				return
			}
		}
		logText = string(h.Log.Tail(maxLogDownload))
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	rep := RunDoctor(ctx, DoctorOptions{Version: h.Version, ConfigDir: h.configDir(), DB: h.Store.Read(), SavePath: h.SavePath,
		FolderBudget: 10 * time.Second, NetTimeout: 5 * time.Second})
	about, _ := json.MarshalIndent(h.aboutView(r.Context()), "", "  ")
	var view any
	if h.HealthView != nil {
		view = h.HealthView(r.Context())
	}
	healthJSON, _ := json.MarshalIndent(view, "", "  ")
	writeSupportBundle(w, []bundleFile{
		{"log.txt", logText},
		{"about.json", string(about) + "\n"},
		{"doctor.txt", rep.Text()},
		{"health.json", string(healthJSON) + "\n"},
	})
}

// Use a fixed allowlist: arbitrary report text cannot be reliably stripped of PII.
func privateDiagnostics(rep Report, migration int) any {
	counts := map[Status]int{StatusOK: 0, StatusWarn: 0, StatusFail: 0}
	for _, check := range rep.Checks {
		if _, ok := counts[check.Status]; ok {
			counts[check.Status]++
		}
	}
	return struct {
		Go        string         `json:"go"`
		OS        string         `json:"os"`
		Migration int            `json:"migration"`
		Doctor    map[Status]int `json:"doctor"`
	}{runtime.Version(), runtime.GOOS + "/" + runtime.GOARCH, migration, counts}
}

func writeSupportBundle(w http.ResponseWriter, files []bundleFile) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	now := time.Now().UTC()
	for _, f := range files {
		fw, err := zw.CreateHeader(&zip.FileHeader{Name: f.name, Method: zip.Deflate, Modified: now})
		if err != nil {
			webserver.Internal(w, "api", err)
			return
		}
		if _, err := fw.Write([]byte(RedactBundle(f.body))); err != nil {
			webserver.Internal(w, "api", err)
			return
		}
	}
	if err := zw.Close(); err != nil {
		webserver.Internal(w, "api", err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="holyarrs-support-`+now.Format("20060102-150405")+`.zip"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
}
