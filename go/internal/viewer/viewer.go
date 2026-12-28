package viewer

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"farmwork/internal/core"
)

//go:embed viewer.html
var viewerHTML []byte

//go:embed assets/*.webp
var assetsFS embed.FS

var allowedAssets = map[string]bool{
	"logo.webp":                true,
	"favicon-32x32.webp":       true,
	"audit-farmhouse.webp":     true,
	"audit-garden.webp":        true,
	"audit-compost.webp":       true,
	"audit-tests.webp":         true,
	"audit-security.webp":      true,
	"audit-performance.webp":   true,
	"audit-accessibility.webp": true,
	"audit-code-quality.webp":  true,
	"main-bg.webp":             true,
}

var allowedOriginRe = regexp.MustCompile(`(?i)^https?://(127\.0\.0\.1|localhost)(:\d+)?$`)

const (
	maxBodyBytes = 512 * 1024
	cspHeader    = "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; font-src https://fonts.gstatic.com; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'"
)

func setSecurityHeaders(h http.Header) {
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", cspHeader)
}

func isWithinRoot(rootDir, targetPath string) bool {
	return core.IsWithinRoot(rootDir, targetPath)
}

func isAllowedHost(hostHeader string) bool {
	h := strings.TrimSpace(hostHeader)
	if h == "" {
		return false
	}
	host := h
	if strings.HasPrefix(h, "[") {
		if splitH, _, err := net.SplitHostPort(h); err == nil {
			host = splitH
		} else {
			host = strings.TrimSuffix(strings.TrimPrefix(h, "["), "]")
		}
	} else if strings.Contains(h, ":") {
		splitH, _, err := net.SplitHostPort(h)
		if err != nil {
			return false
		}
		host = splitH
	}
	switch strings.ToLower(host) {
	case "localhost", "127.0.0.1", "::1":
		return true
	default:
		return false
	}
}

func isAllowedOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	return allowedOriginRe.MatchString(origin)
}

func sendJSON(w http.ResponseWriter, status int, data any) {
	body, err := json.Marshal(data)
	if err != nil {
		body = []byte(`{"error":"json encode error"}`)
		status = http.StatusInternalServerError
	}
	setSecurityHeaders(w.Header())
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func readBody(r *http.Request) (map[string]any, error) {
	limited := io.LimitReader(r.Body, maxBodyBytes+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if len(raw) > maxBodyBytes {
		return nil, fmt.Errorf("Payload too large")
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("Invalid JSON body")
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, nil
}

type FarmDetail struct {
	Health    core.HealthReport  `json:"health"`
	Checklist core.ChecklistData `json:"checklist"`
	Garden    core.GardenData    `json:"garden"`
	Compost   core.CompostData   `json:"compost"`
	Plans     []core.PlanSummary `json:"plans"`
	Beads     core.BeadsState    `json:"beads"`
	Justfile  core.JustfileInfo  `json:"justfile"`
	Docs      []core.FarmDoc     `json:"docs"`
}

func getFarmDetail(farmDir string) FarmDetail {
	return FarmDetail{
		Health:    core.ComputeHealth(farmDir, false),
		Checklist: core.ParseChecklist(farmDir),
		Garden:    core.ParseGarden(farmDir),
		Compost:   core.ParseCompost(farmDir),
		Plans:     core.ListPlans(farmDir),
		Beads:     core.GetBeadsState(farmDir, true),
		Justfile:  core.DetectJustfile(farmDir),
		Docs:      core.ReadFarmDocs(farmDir),
	}
}

type Server struct {
	rootDir string
	mux     *http.ServeMux
	mu      sync.Mutex
	clients map[chan string]struct{}
	stopCh  chan struct{}
	once    sync.Once
}

func NewServer(rootDir string) *Server {
	s := &Server{
		rootDir: core.ResolveProjectPath(rootDir),
		mux:     http.NewServeMux(),
		clients: map[chan string]struct{}{},
		stopCh:  make(chan struct{}),
	}
	s.mux.HandleFunc("/", s.handle)
	go s.watchLoop()
	return s
}

func (s *Server) Handler() http.Handler {
	return s.mux
}

func (s *Server) Close() {
	s.once.Do(func() {
		close(s.stopCh)
	})
}

func (s *Server) snapshotFingerprint() string {
	scanned := core.ScanFarms(s.rootDir)
	var b strings.Builder
	for _, f := range scanned.Farms {
		for _, sub := range []string{"", "_AUDIT", "_PLANS", ".bleeds"} {
			p := f.Path
			if sub != "" {
				p = filepath.Join(f.Path, sub)
			}
			if info, err := os.Stat(p); err == nil {
				fmt.Fprintf(&b, "%s:%d;", p, info.ModTime().UnixNano())
			}
		}
	}
	return b.String()
}

func (s *Server) watchLoop() {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	last := ""
	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			s.mu.Lock()
			hasClients := len(s.clients) > 0
			s.mu.Unlock()
			if !hasClients {
				continue
			}
			cur := s.snapshotFingerprint()
			if last != "" && cur != last {
				payload := fmt.Sprintf("event: change\ndata: {\"ts\":%d}\n\n", time.Now().UnixMilli())
				s.mu.Lock()
				for ch := range s.clients {
					select {
					case ch <- payload:
					default:
					}
				}
				s.mu.Unlock()
			}
			last = cur
		}
	}
}

func (s *Server) resolveSafeTarget(w http.ResponseWriter, rawPath string) (string, bool) {
	target := strings.TrimSpace(rawPath)
	if target == "" {
		target = s.rootDir
	}
	if !isWithinRoot(s.rootDir, target) {
		sendJSON(w, http.StatusForbidden, map[string]any{"error": "Path outside viewer root"})
		return "", false
	}
	return target, true
}

func bodyStr(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

func bodyOptStr(m map[string]any, key string) *string {
	v, ok := m[key]
	if !ok || v == nil {
		return nil
	}
	s := bodyStr(m, key)
	return &s
}

func bodyBool(m map[string]any, key string) bool {
	b, _ := m[key].(bool)
	return b
}

func bodyStrSlice(m map[string]any, key string) []string {
	arr, ok := m[key].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, it := range arr {
		if s, ok := it.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	if !isAllowedHost(r.Host) {
		sendJSON(w, http.StatusForbidden, map[string]any{"error": "Forbidden host"})
		return
	}
	pathname := r.URL.Path

	if r.Method == http.MethodGet && pathname == "/" {
		setSecurityHeaders(w.Header())
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Length", strconv.Itoa(len(viewerHTML)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(viewerHTML)
		return
	}

	if r.Method == http.MethodGet && pathname == "/api/events" {
		flusher, ok := w.(http.Flusher)
		if !ok {
			sendJSON(w, http.StatusInternalServerError, map[string]any{"error": "Streaming unsupported"})
			return
		}
		setSecurityHeaders(w.Header())
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache, no-transform")
		w.Header().Set("Connection", "keep-alive")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(": connected\n\n"))
		flusher.Flush()

		ch := make(chan string, 4)
		s.mu.Lock()
		s.clients[ch] = struct{}{}
		s.mu.Unlock()
		defer func() {
			s.mu.Lock()
			delete(s.clients, ch)
			s.mu.Unlock()
		}()

		for {
			select {
			case <-r.Context().Done():
				return
			case <-s.stopCh:
				return
			case msg := <-ch:
				_, _ = w.Write([]byte(msg))
				flusher.Flush()
			}
		}
	}

	if r.Method == http.MethodGet && strings.HasPrefix(pathname, "/assets/") {
		fileName := filepath.Base(strings.TrimPrefix(pathname, "/assets/"))
		if !allowedAssets[fileName] {
			sendJSON(w, http.StatusNotFound, map[string]any{"error": "Asset not found"})
			return
		}
		data, err := assetsFS.ReadFile("assets/" + fileName)
		if err != nil {
			sendJSON(w, http.StatusNotFound, map[string]any{"error": "Asset missing"})
			return
		}
		setSecurityHeaders(w.Header())
		w.Header().Set("Content-Type", "image/webp")
		w.Header().Set("Cache-Control", "public, max-age=86400, immutable")
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return
	}

	if r.Method == http.MethodGet && pathname == "/api/farms" {
		scanned := core.ScanFarms(s.rootDir)
		for i := range scanned.Farms {
			scanned.Farms[i].DocCount = core.CountFarmDocs(scanned.Farms[i].Path)
		}
		sendJSON(w, http.StatusOK, map[string]any{
			"version": core.Version,
			"root":    scanned.Root,
			"farms":   scanned.Farms,
		})
		return
	}

	if r.Method == http.MethodGet && pathname == "/api/farm" {
		target, ok := s.resolveSafeTarget(w, r.URL.Query().Get("path"))
		if !ok {
			return
		}
		sendJSON(w, http.StatusOK, getFarmDetail(target))
		return
	}

	if r.Method == http.MethodPost && strings.HasPrefix(pathname, "/api/") {
		if !isAllowedOrigin(r) {
			sendJSON(w, http.StatusForbidden, map[string]any{"error": "Cross-origin POST blocked"})
			return
		}
		body, err := readBody(r)
		if err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		target, ok := s.resolveSafeTarget(w, bodyStr(body, "path"))
		if !ok {
			return
		}
		res, found, err := s.dispatchPost(pathname, target, body)
		if !found {
			sendJSON(w, http.StatusNotFound, map[string]any{"error": "Not found"})
			return
		}
		if err != nil {
			statusCode := http.StatusBadRequest
			resp := map[string]any{"error": err.Error()}
			if lerr, isLeg := core.IsLegacyError(err); isLeg {
				statusCode = http.StatusConflict
				resp["code"] = lerr.Code
			}
			sendJSON(w, statusCode, resp)
			return
		}
		sendJSON(w, http.StatusOK, res)
		return
	}

	sendJSON(w, http.StatusNotFound, map[string]any{"error": "Not found"})
}

func (s *Server) dispatchPost(pathname, target string, body map[string]any) (any, bool, error) {
	switch pathname {
	case "/api/gates":
		res, err := core.RunGates(target, bodyStrSlice(body, "only"), 0)
		return res, true, err
	case "/api/security":
		return core.RunSecurityScan(target, bodyBool(body, "skipDeps"), 0), true, nil
	case "/api/code-quality":
		return core.RunCodeQualityScan(target, 0, true, 0), true, nil
	case "/api/audit":
		if _, err := core.RunAudit(target); err != nil {
			return nil, true, err
		}
		return getFarmDetail(target), true, nil
	case "/api/checklist/toggle":
		if _, err := core.SetChecklistItem(target, bodyStr(body, "id"), bodyStr(body, "state"), nil, nil); err != nil {
			return nil, true, err
		}
		return getFarmDetail(target), true, nil
	case "/api/checklist/add":
		group := bodyStr(body, "group")
		if group == "" {
			group = core.BigPlansGroup
		}
		if _, err := core.AddChecklistItem(target, group, bodyStr(body, "title"), bodyOptStr(body, "beadsId"), bodyOptStr(body, "planPath")); err != nil {
			return nil, true, err
		}
		return getFarmDetail(target), true, nil
	case "/api/checklist/link":
		if _, err := core.LinkChecklistItem(target, bodyStr(body, "id"), bodyOptStr(body, "beadsId"), bodyOptStr(body, "planPath")); err != nil {
			return nil, true, err
		}
		return getFarmDetail(target), true, nil
	case "/api/garden/plant":
		if _, err := core.PlantIdea(target, bodyStr(body, "title"), bodyStr(body, "description"), nil); err != nil {
			return nil, true, err
		}
		return getFarmDetail(target), true, nil
	case "/api/garden/compost":
		reason := bodyStr(body, "reason")
		if reason == "" {
			reason = "Retired from Local Viewer"
		}
		if _, err := core.CompostIdea(target, bodyStr(body, "title"), reason, ""); err != nil {
			return nil, true, err
		}
		return getFarmDetail(target), true, nil
	case "/api/plan/create":
		if _, err := core.CreatePlan(target, core.CreatePlanOptions{
			Title:    bodyStr(body, "title"),
			Summary:  bodyStr(body, "summary"),
			FromIdea: bodyStr(body, "fromIdea"),
		}); err != nil {
			return nil, true, err
		}
		return getFarmDetail(target), true, nil
	case "/api/plan/complete":
		if _, err := core.CompletePlan(target, bodyStr(body, "plan")); err != nil {
			return nil, true, err
		}
		return getFarmDetail(target), true, nil
	case "/api/plan/to-beads":
		if _, err := core.GraduatePlanToBeads(target, bodyStr(body, "plan")); err != nil {
			return nil, true, err
		}
		return getFarmDetail(target), true, nil
	case "/api/beads/init":
		if _, err := core.InitBeads(target, bodyStr(body, "prefix")); err != nil {
			return nil, true, err
		}
		return getFarmDetail(target), true, nil
	case "/api/beads/create":
		prio := 2
		if f, ok := body["priority"].(float64); ok {
			prio = int(f)
		}
		itype := bodyStr(body, "type")
		if itype == "" {
			itype = "task"
		}
		if _, err := core.RunBeadsAction(target, core.BeadsActionOptions{
			Action:      "create",
			Title:       bodyStr(body, "title"),
			Type:        itype,
			Priority:    &prio,
			Description: bodyStr(body, "description"),
		}); err != nil {
			return nil, true, err
		}
		return getFarmDetail(target), true, nil
	case "/api/beads/update":
		if _, err := core.RunBeadsAction(target, core.BeadsActionOptions{
			Action: "update",
			ID:     bodyStr(body, "id"),
			Status: bodyStr(body, "status"),
		}); err != nil {
			return nil, true, err
		}
		return getFarmDetail(target), true, nil
	case "/api/beads/close":
		reason := bodyStr(body, "reason")
		if reason == "" {
			reason = "Completed from Local Viewer"
		}
		if _, err := core.RunBeadsAction(target, core.BeadsActionOptions{
			Action: "close",
			ID:     bodyStr(body, "id"),
			Reason: reason,
		}); err != nil {
			return nil, true, err
		}
		return getFarmDetail(target), true, nil
	case "/api/beads/sync":
		res, err := core.RunBeadsAction(target, core.BeadsActionOptions{Action: "sync"})
		if err != nil {
			return nil, true, err
		}
		out := map[string]any{"detail": getFarmDetail(target)}
		if m, ok := res.(map[string]any); ok {
			for k, v := range m {
				out[k] = v
			}
		}
		return out, true, nil
	case "/api/just/init":
		if _, err := core.InitJustfile(target, bodyBool(body, "force")); err != nil {
			return nil, true, err
		}
		return getFarmDetail(target), true, nil
	case "/api/just/run":
		res, err := core.RunJustRecipe(target, bodyStr(body, "recipe"), bodyStrSlice(body, "args"), 0)
		if err != nil {
			return nil, true, err
		}
		return res, true, nil
	}
	return nil, false, nil
}

func ListenWithFallback(host string, startPort, maxAttempts int) (net.Listener, int, error) {
	if startPort <= 0 {
		startPort = 4174
	}
	if maxAttempts <= 0 {
		maxAttempts = 20
	}
	port := startPort
	var lastErr error
	for i := 0; i < maxAttempts; i++ {
		ln, err := net.Listen("tcp", fmt.Sprintf("%s:%d", host, port))
		if err == nil {
			return ln, port, nil
		}
		lastErr = err
		port++
	}
	return nil, 0, fmt.Errorf("no available port starting at %d: %w", startPort, lastErr)
}

func OpenBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", "", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}
