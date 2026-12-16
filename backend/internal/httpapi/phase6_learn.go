package httpapi

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
)

func (s *Server) registerPhase6Routes(r chi.Router) {
	r.Get("/learn/modules", s.handleListLearnModules)
	r.Get("/learn/modules/{id}", s.handleGetLearnModule)
	r.Get("/learn/progress", s.handleGetLearnProgress)
	r.Put("/learn/progress", s.handleSaveLearnProgress)
}

type learnModuleMeta struct {
	ID         string `json:"id"`
	Slug       string `json:"slug"`
	Title      string `json:"title"`
	Track      string `json:"track"`
	TrackOrder int    `json:"track_order"`
	FilePath   string `json:"file_path"`
	ReadMins   int    `json:"read_mins"`
}

func learnDocsDir() string {
	candidates := []string{
		os.Getenv("LEARNING_DOCS_DIR"),
		"docs/learning",
		"../docs/learning",
		"../../docs/learning",
	}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			return c
		}
	}
	return "docs/learning"
}

func trackForModuleNum(num int) (string, int) {
	switch {
	case num <= 3:
		return "EventForge Architecture", 1
	case num <= 8:
		return "Go & Backend Engineering", 2
	case num <= 12:
		return "PostgreSQL & Database Engineering", 3
	case num <= 17:
		return "RabbitMQ & Messaging", 4
	case num <= 25:
		return "Distributed Systems & Reliability", 5
	case num <= 40:
		return "Rust & Parallel Computing", 6
	case num <= 45:
		return "Authentication & Multi-Tenancy", 7
	case num <= 51:
		return "Workflow Orchestration & Algorithms", 8
	case num <= 58:
		return "CLI, SDKs, Webhooks & Product Design", 9
	case num <= 65:
		return "Valkey & Apache Kafka", 10
	case num <= 70:
		return "Observability (OTEL, Prometheus, Grafana)", 11
	default:
		return "Kubernetes, OpenTofu & Cloud Concepts", 12
	}
}

func extractTitleAndReadMins(raw string, fallback string) (string, int) {
	title := fallback
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "# ") {
			title = strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
			break
		}
	}
	words := len(strings.Fields(raw))
	mins := words / 180
	if mins < 3 {
		mins = 3
	}
	return title, mins
}

func loadLearnCatalog() ([]learnModuleMeta, map[string]string) {
	dir := learnDocsDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []learnModuleMeta{}, map[string]string{}
	}
	metas := make([]learnModuleMeta, 0, len(entries))
	byID := make(map[string]string, len(entries))

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		name := e.Name()
		if len(name) < 4 || name[2] != '_' {
			continue
		}
		id := name[:2]
		num, err := strconv.Atoi(id)
		if err != nil {
			continue
		}
		full := filepath.Join(dir, name)
		rawBytes, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		slug := strings.TrimSuffix(name, ".md")
		title, mins := extractTitleAndReadMins(string(rawBytes), slug)
		track, trackOrder := trackForModuleNum(num)
		metas = append(metas, learnModuleMeta{
			ID:         id,
			Slug:       slug,
			Title:      title,
			Track:      track,
			TrackOrder: trackOrder,
			FilePath:   "docs/learning/" + name,
			ReadMins:   mins,
		})
		byID[id] = full
	}

	sort.Slice(metas, func(i, j int) bool {
		return metas[i].ID < metas[j].ID
	})
	return metas, byID
}

func (s *Server) handleListLearnModules(w http.ResponseWriter, r *http.Request) {
	metas, _ := loadLearnCatalog()
	s.writeJSON(w, http.StatusOK, map[string]any{
		"total":   len(metas),
		"modules": metas,
	})
}

func (s *Server) handleGetLearnModule(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(chi.URLParam(r, "id"))
	if len(id) != 2 {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_MODULE_ID", "module id must be a 2-digit number (00-82)")
		return
	}
	metas, byID := loadLearnCatalog()
	path, ok := byID[id]
	if !ok {
		s.writeError(w, r, http.StatusNotFound, "NOT_FOUND", "learning module not found")
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "READ_ERROR", "failed to read module")
		return
	}
	var meta learnModuleMeta
	for _, m := range metas {
		if m.ID == id {
			meta = m
			break
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"module":  meta,
		"content": string(raw),
	})
}

type learnProgressPayload struct {
	CompletedModules  []string          `json:"completed_modules"`
	BookmarkedModules []string          `json:"bookmarked_modules"`
	CurrentModule     string            `json:"current_module"`
	Notes             map[string]string `json:"notes"`
	QuizResults       map[string]any    `json:"quiz_results"`
	RevisionQueue     []string          `json:"revision_queue"`
}

func (s *Server) handleGetLearnProgress(w http.ResponseWriter, r *http.Request) {
	p := principalFromCtx(r.Context())
	if p == nil || p.User == nil || s.pool == nil {
		s.writeJSON(w, http.StatusOK, map[string]any{
			"persisted": false,
			"progress": learnProgressPayload{
				CompletedModules:  []string{},
				BookmarkedModules: []string{},
				CurrentModule:     "00",
				Notes:             map[string]string{},
				QuizResults:       map[string]any{},
				RevisionQueue:     []string{},
			},
		})
		return
	}

	var compRaw, bookRaw, notesRaw, quizRaw, revRaw []byte
	var currentMod string
	err := s.pool.QueryRow(r.Context(), `
		SELECT completed_modules, bookmarked_modules, current_module, notes, quiz_results, revision_queue
		FROM learning_progress
		WHERE user_id = $1
	`, p.User.ID).Scan(&compRaw, &bookRaw, &currentMod, &notesRaw, &quizRaw, &revRaw)
	if err != nil {
		s.writeJSON(w, http.StatusOK, map[string]any{
			"persisted": true,
			"progress": learnProgressPayload{
				CompletedModules:  []string{},
				BookmarkedModules: []string{},
				CurrentModule:     "00",
				Notes:             map[string]string{},
				QuizResults:       map[string]any{},
				RevisionQueue:     []string{},
			},
		})
		return
	}

	out := learnProgressPayload{
		CurrentModule: currentMod,
		Notes:         map[string]string{},
		QuizResults:   map[string]any{},
	}
	_ = json.Unmarshal(compRaw, &out.CompletedModules)
	_ = json.Unmarshal(bookRaw, &out.BookmarkedModules)
	_ = json.Unmarshal(notesRaw, &out.Notes)
	_ = json.Unmarshal(quizRaw, &out.QuizResults)
	_ = json.Unmarshal(revRaw, &out.RevisionQueue)

	s.writeJSON(w, http.StatusOK, map[string]any{
		"persisted": true,
		"progress":  out,
	})
}

func (s *Server) handleSaveLearnProgress(w http.ResponseWriter, r *http.Request) {
	p := principalFromCtx(r.Context())
	if p == nil || p.User == nil {
		s.writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "sign in to persist learning progress")
		return
	}
	var req learnProgressPayload
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid progress payload")
		return
	}
	if req.CompletedModules == nil {
		req.CompletedModules = []string{}
	}
	if req.BookmarkedModules == nil {
		req.BookmarkedModules = []string{}
	}
	if req.Notes == nil {
		req.Notes = map[string]string{}
	}
	if req.QuizResults == nil {
		req.QuizResults = map[string]any{}
	}
	if req.RevisionQueue == nil {
		req.RevisionQueue = []string{}
	}
	if req.CurrentModule == "" {
		req.CurrentModule = "00"
	}

	compRaw, _ := json.Marshal(req.CompletedModules)
	bookRaw, _ := json.Marshal(req.BookmarkedModules)
	notesRaw, _ := json.Marshal(req.Notes)
	quizRaw, _ := json.Marshal(req.QuizResults)
	revRaw, _ := json.Marshal(req.RevisionQueue)

	_, err := s.pool.Exec(r.Context(), `
		INSERT INTO learning_progress (
			user_id, completed_modules, bookmarked_modules, current_module, notes, quiz_results, revision_queue, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
		ON CONFLICT (user_id) DO UPDATE SET
			completed_modules  = EXCLUDED.completed_modules,
			bookmarked_modules = EXCLUDED.bookmarked_modules,
			current_module     = EXCLUDED.current_module,
			notes              = EXCLUDED.notes,
			quiz_results       = EXCLUDED.quiz_results,
			revision_queue     = EXCLUDED.revision_queue,
			updated_at         = NOW()
	`, p.User.ID, compRaw, bookRaw, req.CurrentModule, notesRaw, quizRaw, revRaw)
	if err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "DB_ERROR", "failed to save learning progress")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"saved": true, "progress": req})
}
