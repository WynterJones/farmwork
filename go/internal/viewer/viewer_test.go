package viewer_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farmwork/internal/core"
	"farmwork/internal/viewer"
)

func postJSON(t *testing.T, url string, origin string, payload any) *http.Response {
	t.Helper()
	b, _ := json.Marshal(payload)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestViewerSecurityHeadersAPIAndLegacyConflict(t *testing.T) {
	workspace := t.TempDir()
	appA := filepath.Join(workspace, "alpha-app")
	appB := filepath.Join(workspace, "beta-app")
	legacyDir := filepath.Join(workspace, "old-v1")
	_ = os.MkdirAll(appA, 0o755)
	_ = os.MkdirAll(appB, 0o755)
	_ = os.MkdirAll(filepath.Join(legacyDir, "_AUDIT"), 0o755)
	_ = os.MkdirAll(filepath.Join(legacyDir, "_OFFICE"), 0o755)
	_ = os.WriteFile(filepath.Join(legacyDir, "_AUDIT", "FARMHOUSE.md"), []byte("# Legacy\n"), 0o644)

	if _, err := core.InitProject(appA, core.InitOptions{ProjectName: "Alpha App", IncludeBeads: core.BoolPtr(false)}); err != nil {
		t.Fatal(err)
	}
	if _, err := core.InitProject(appB, core.InitOptions{ProjectName: "Beta App", IncludeBeads: core.BoolPtr(false)}); err != nil {
		t.Fatal(err)
	}

	if got := len(core.ScanFarms(workspace).Farms); got != 3 {
		t.Fatalf("expected 3 scanned farms, got %d", got)
	}

	vs := viewer.NewServer(workspace)
	defer vs.Close()
	ts := httptest.NewServer(vs.Handler())
	defer ts.Close()

	// 1. HTML shell: security headers + WCAG landmarks
	res, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	bodyBytes, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 ||
		res.Header.Get("X-Frame-Options") != "DENY" ||
		res.Header.Get("X-Content-Type-Options") != "nosniff" ||
		res.Header.Get("Referrer-Policy") != "no-referrer" ||
		!strings.Contains(res.Header.Get("Content-Security-Policy"), "default-src 'self'") {
		t.Fatalf("missing security headers: %+v", res.Header)
	}
	html := string(bodyBytes)
	for _, needle := range []string{"Local Farm Viewer", `class="skip-link"`, `aria-live="polite"`, `role="tablist"`, "prefers-reduced-motion"} {
		if !strings.Contains(html, needle) {
			t.Fatalf("viewer HTML missing %q", needle)
		}
	}

	// 2. Portfolio API with docCount
	listRes, _ := http.Get(ts.URL + "/api/farms")
	var listData struct {
		Version string              `json:"version"`
		Farms   []core.HealthReport `json:"farms"`
	}
	_ = json.NewDecoder(listRes.Body).Decode(&listData)
	listRes.Body.Close()
	if len(listData.Farms) != 3 || listData.Farms[0].DocCount < 4 {
		t.Fatalf("unexpected farms list: %+v", listData)
	}

	// 3. Path traversal & symlink escape -> 403 (including non-existent child beneath symlink!)
	forbRes, _ := http.Get(ts.URL + "/api/farm?path=/etc")
	forbRes.Body.Close()
	if forbRes.StatusCode != 403 {
		t.Fatalf("expected 403 for /etc, got %d", forbRes.StatusCode)
	}
	escapeLink := filepath.Join(workspace, "escape-link")
	_ = os.Symlink("/etc", escapeLink)
	symRes, _ := http.Get(ts.URL + "/api/farm?path=" + escapeLink)
	symRes.Body.Close()
	if symRes.StatusCode != 403 {
		t.Fatalf("expected 403 for symlink escape, got %d", symRes.StatusCode)
	}
	nonExistSym := filepath.Join(escapeLink, "brand-new-nonexistent-dir")
	nonExistRes, _ := http.Get(ts.URL + "/api/farm?path=" + nonExistSym)
	nonExistRes.Body.Close()
	if nonExistRes.StatusCode != 403 {
		t.Fatalf("expected 403 for non-existent path through symlink escape, got %d", nonExistRes.StatusCode)
	}

	// 3b. DNS rebinding Host header protection -> 403
	rebindReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/farms", nil)
	rebindReq.Host = "evil.example:4174"
	rebindRes, err := http.DefaultClient.Do(rebindReq)
	if err != nil {
		t.Fatal(err)
	}
	rebindRes.Body.Close()
	if rebindRes.StatusCode != 403 {
		t.Fatalf("expected 403 for foreign Host header (DNS rebinding), got %d", rebindRes.StatusCode)
	}

	// 3c. Symlinked _AUDIT/*.md pointing outside root must NOT leak file contents
	_ = os.Symlink("/etc/hosts", filepath.Join(appA, "_AUDIT", "LEAK.md"))
	farmRes, _ := http.Get(ts.URL + "/api/farm?path=" + appA)
	var farmDetail viewer.FarmDetail
	_ = json.NewDecoder(farmRes.Body).Decode(&farmDetail)
	farmRes.Body.Close()
	for _, doc := range farmDetail.Docs {
		if doc.Path == "_AUDIT/LEAK.md" {
			t.Fatalf("symlinked _AUDIT/LEAK.md pointing outside root must not be read")
		}
	}

	// 4. CSRF Origin check
	csrfRes := postJSON(t, ts.URL+"/api/audit", "https://evil.example", map[string]any{"path": appA})
	csrfRes.Body.Close()
	if csrfRes.StatusCode != 403 {
		t.Fatalf("expected 403 CSRF block, got %d", csrfRes.StatusCode)
	}

	// 5. Legacy repo mutation returns 409 Conflict
	conflictRes := postJSON(t, ts.URL+"/api/audit", ts.URL, map[string]any{"path": legacyDir})
	conflictRes.Body.Close()
	if conflictRes.StatusCode != 409 {
		t.Fatalf("expected 409 for legacy audit, got %d", conflictRes.StatusCode)
	}

	// 6. Localhost origin toggle checklist
	toggleRes := postJSON(t, ts.URL+"/api/checklist/toggle", ts.URL, map[string]any{"path": appA, "id": 2, "state": "complete"})
	var detail viewer.FarmDetail
	_ = json.NewDecoder(toggleRes.Body).Decode(&detail)
	toggleRes.Body.Close()
	if toggleRes.StatusCode != 200 || detail.Checklist.Items[1].State != "complete" {
		t.Fatalf("expected checklist toggle 200 complete")
	}

	// 7. Gates, Security, Code Quality
	gRes := postJSON(t, ts.URL+"/api/gates", "", map[string]any{"path": appA})
	var gData core.GatesRunResult
	_ = json.NewDecoder(gRes.Body).Decode(&gData)
	gRes.Body.Close()
	if gRes.StatusCode != 200 || !gData.AllPassed {
		t.Fatalf("expected gates passed, got %+v", gData)
	}

	cqRes := postJSON(t, ts.URL+"/api/code-quality", "", map[string]any{"path": appA})
	var cqData core.CodeQualityScanResult
	_ = json.NewDecoder(cqRes.Body).Decode(&cqData)
	cqRes.Body.Close()
	if cqRes.StatusCode != 200 || !cqData.Clean {
		t.Fatalf("expected code-quality clean")
	}

	// 8. Embedded webp assets served safely + non-whitelisted 404
	logoRes, _ := http.Get(ts.URL + "/assets/logo.webp")
	logoRes.Body.Close()
	if logoRes.StatusCode != 200 || logoRes.Header.Get("Content-Type") != "image/webp" {
		t.Fatalf("expected logo.webp 200 image/webp, got %d %s", logoRes.StatusCode, logoRes.Header.Get("Content-Type"))
	}
	badAsset, _ := http.Get(ts.URL + "/assets/secret.txt")
	badAsset.Body.Close()
	if badAsset.StatusCode != 404 {
		t.Fatalf("expected 404 for secret.txt, got %d", badAsset.StatusCode)
	}

	// 9. Plan create + complete
	cpRes := postJSON(t, ts.URL+"/api/plan/create", "", map[string]any{"path": appA, "title": "Viewer Plan", "summary": "From UI"})
	var cpDetail viewer.FarmDetail
	_ = json.NewDecoder(cpRes.Body).Decode(&cpDetail)
	cpRes.Body.Close()
	if cpRes.StatusCode != 200 || len(cpDetail.Plans) != 1 {
		t.Fatalf("expected 1 plan created")
	}
	doneRes := postJSON(t, ts.URL+"/api/plan/complete", "", map[string]any{"path": appA, "plan": "VIEWER_PLAN"})
	var doneDetail viewer.FarmDetail
	_ = json.NewDecoder(doneRes.Body).Decode(&doneDetail)
	doneRes.Body.Close()
	if doneRes.StatusCode != 200 || !doneDetail.Plans[0].Completed {
		t.Fatalf("expected plan completed")
	}

	// 10. SSE /api/events
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	sseReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/events", nil)
	sseRes, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatal(err)
	}
	if sseRes.StatusCode != 200 || !strings.Contains(sseRes.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("unexpected SSE response: %d %s", sseRes.StatusCode, sseRes.Header.Get("Content-Type"))
	}
	sseRes.Body.Close()
}
