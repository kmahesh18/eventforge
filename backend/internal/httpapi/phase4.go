package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kmahesh18/eventforge/backend/internal/auth"
	"github.com/kmahesh18/eventforge/backend/internal/scheduler"
	"github.com/kmahesh18/eventforge/backend/internal/webhooks"
	"github.com/kmahesh18/eventforge/backend/internal/workflows"
)

const sessionCookieName = "ef_session"

type principalCtxKey struct{}

func principalFromCtx(ctx context.Context) *auth.Principal {
	p, _ := ctx.Value(principalCtxKey{}).(*auth.Principal)
	return p
}

// authContextMiddleware resolves either an API Key (`Authorization: Bearer ef_live_...` or `X-API-Key`)
// OR an HTTP-only session cookie (`ef_session`) into a *auth.Principal on the request context.
func (s *Server) authContextMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.authSvc == nil {
			next.ServeHTTP(w, r)
			return
		}

		// 1. Check API Key first (programmatic clients: CLI, Python SDK, TypeScript SDK, curl)
		rawAPIKey := ""
		if hdr := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(hdr, "Bearer ") {
			rawAPIKey = strings.TrimSpace(strings.TrimPrefix(hdr, "Bearer "))
		} else if hdr := strings.TrimSpace(r.Header.Get("X-API-Key")); hdr != "" {
			rawAPIKey = hdr
		}
		if rawAPIKey != "" {
			key, err := s.authSvc.AuthenticateAPIKey(r.Context(), rawAPIKey)
			if err != nil {
				s.writeError(w, r, http.StatusUnauthorized, "INVALID_API_KEY", err.Error())
				return
			}
			p := &auth.Principal{
				AuthMethod:     "api_key",
				APIKey:         key,
				ProjectID:      key.ProjectID,
				OrganizationID: key.OrganizationID,
				Role:           auth.RoleDeveloper,
				Scopes:         key.Scopes,
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalCtxKey{}, p)))
			return
		}

		// 2. Check HTTP-only browser session cookie
		if cookie, err := r.Cookie(sessionCookieName); err == nil && cookie.Value != "" {
			user, sess, err := s.authSvc.ValidateSession(r.Context(), cookie.Value)
			if err == nil {
				// Enforce CSRF token on state-changing cookie-authenticated requests
				if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
					if !strings.HasPrefix(r.URL.Path, "/api/v1/auth/login") &&
						!strings.HasPrefix(r.URL.Path, "/api/v1/auth/register") {
						csrf := strings.TrimSpace(r.Header.Get("X-CSRF-Token"))
						if csrf == "" || csrf != sess.CSRFToken {
							s.writeError(w, r, http.StatusForbidden, "CSRF_TOKEN_INVALID", "missing or invalid X-CSRF-Token header")
							return
						}
					}
				}

				p := &auth.Principal{
					AuthMethod: "session",
					User:       &user,
					SessionID:  &sess.ID,
					CSRFToken:  sess.CSRFToken,
				}

				// Resolve active project from X-Project-ID header or ?project_id= query, defaulting to user's first project
				reqProj := strings.TrimSpace(r.Header.Get("X-Project-ID"))
				if reqProj == "" {
					reqProj = strings.TrimSpace(r.URL.Query().Get("project_id"))
				}
				if reqProj != "" {
					projID, err := uuid.Parse(reqProj)
					if err != nil {
						s.writeError(w, r, http.StatusBadRequest, "INVALID_PROJECT_ID", "invalid X-Project-ID UUID")
						return
					}
					role, orgID, err := s.authSvc.ResolveProjectAccess(r.Context(), user.ID, projID)
					if err != nil {
						s.writeError(w, r, http.StatusForbidden, "PROJECT_ACCESS_DENIED", "you do not have access to this project")
						return
					}
					p.ProjectID = projID
					p.OrganizationID = orgID
					p.Role = role
				} else if projects, err := s.authSvc.ListUserProjects(r.Context(), user.ID); err == nil && len(projects) > 0 {
					p.ProjectID = projects[0].ID
					p.OrganizationID = projects[0].OrganizationID
					p.Role = projects[0].Role
				}

				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalCtxKey{}, p)))
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAuth(w http.ResponseWriter, r *http.Request, perm string) *auth.Principal {
	p := principalFromCtx(r.Context())
	if p == nil {
		s.writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required (session cookie or API key)")
		return nil
	}
	if perm != "" && !p.HasPermission(perm) {
		s.writeError(w, r, http.StatusForbidden, "FORBIDDEN", "missing required permission: "+perm)
		return nil
	}
	return p
}

// enforceTenantPermission checks permission if a Principal is present on legacy Phase 1-3 routes,
// ensuring strict RBAC and multi-tenant isolation for all authenticated users and API keys.
func (s *Server) enforceTenantPermission(w http.ResponseWriter, r *http.Request, perm string) (*auth.Principal, bool) {
	p := principalFromCtx(r.Context())
	if p == nil {
		return nil, true
	}
	if perm != "" && !p.HasPermission(perm) {
		s.writeError(w, r, http.StatusForbidden, "FORBIDDEN", "missing required permission: "+perm)
		return nil, false
	}
	return p, true
}

func (s *Server) tagResourceProject(ctx context.Context, table string, id, projectID uuid.UUID) {
	if s.pool == nil || projectID == uuid.Nil {
		return
	}
	switch table {
	case "jobs", "artifacts", "batches":
		_, _ = s.pool.Exec(ctx, "UPDATE "+table+" SET project_id = $2 WHERE id = $1", id, projectID)
	}
}

func (s *Server) verifyResourceProject(ctx context.Context, table string, id, projectID uuid.UUID) bool {
	if s.pool == nil || projectID == uuid.Nil {
		return true
	}
	var owner *uuid.UUID
	switch table {
	case "jobs", "batches":
		if err := s.pool.QueryRow(ctx, "SELECT project_id FROM "+table+" WHERE id = $1", id).Scan(&owner); err != nil {
			return false
		}
		return owner != nil && *owner == projectID
	case "artifacts":
		// An artifact belongs to projectID if artifacts.project_id matches OR a job in projectID produced it.
		var ok bool
		err := s.pool.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM artifacts WHERE id = $1 AND project_id = $2
				UNION ALL
				SELECT 1 FROM jobs WHERE output_artifact_id = $1 AND project_id = $2
			)
		`, id, projectID).Scan(&ok)
		return err == nil && ok
	}
	return false
}

func (s *Server) setSessionCookie(w http.ResponseWriter, rawToken string, expiresAt time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    rawToken,
		Path:     "/",
		Expires:  expiresAt,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   false, // Localhost HTTP dev; set true behind HTTPS TLS in production
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) registerPhase4Routes(r chi.Router) {
	// --- 4A: Authentication & Profile ---
	r.Post("/auth/register", s.handleRegister)
	r.Post("/auth/login", s.handleLogin)
	r.Post("/auth/logout", s.handleLogout)
	r.Post("/auth/logout-all", s.handleLogoutAll)
	r.Get("/auth/me", s.handleAuthMe)
	r.Patch("/auth/profile", s.handleUpdateProfile)
	r.Post("/auth/password", s.handleChangePassword)
	r.Get("/auth/sessions", s.handleListSessions)
	r.Delete("/auth/sessions/{id}", s.handleRevokeSession)

	// --- 4A & 4B: Organizations, Projects, Members, API Keys, Audit Logs ---
	r.Get("/organizations", s.handleListOrganizations)
	r.Post("/organizations", s.handleCreateOrganization)
	r.Get("/organizations/{id}/members", s.handleListOrgMembers)
	r.Post("/organizations/{id}/members", s.handleAddOrgMember)
	r.Delete("/organizations/{id}/members/{userID}", s.handleRemoveOrgMember)

	r.Get("/projects", s.handleListProjects)
	r.Post("/projects", s.handleCreateProject)
	r.Patch("/projects/{id}", s.handleUpdateProject)

	r.Get("/projects/{id}/api-keys", s.handleListAPIKeys)
	r.Post("/projects/{id}/api-keys", s.handleCreateAPIKey)
	r.Delete("/projects/{id}/api-keys/{keyID}", s.handleRevokeAPIKey)
	r.Get("/projects/{id}/audit-logs", s.handleListAuditLogs)

	// --- 4C: Durable Schedules ---
	r.Get("/schedules", s.handleListSchedules)
	r.Post("/schedules", s.handleCreateSchedule)
	r.Post("/schedules/preview", s.handlePreviewSchedule)
	r.Get("/schedules/{id}", s.handleGetSchedule)
	r.Delete("/schedules/{id}", s.handleDeleteSchedule)
	r.Post("/schedules/{id}/pause", s.handlePauseSchedule)
	r.Post("/schedules/{id}/resume", s.handleResumeSchedule)
	r.Post("/schedules/{id}/trigger", s.handleTriggerSchedule)
	r.Get("/schedules/{id}/runs", s.handleListScheduleRuns)

	// --- 4D & 4E: Workflows ---
	r.Get("/workflows", s.handleListWorkflows)
	r.Post("/workflows", s.handleCreateWorkflow)
	r.Post("/workflows/validate", s.handleValidateWorkflow)
	r.Get("/workflows/{id}", s.handleGetWorkflow)
	r.Put("/workflows/{id}", s.handleUpdateWorkflow)
	r.Delete("/workflows/{id}", s.handleDeleteWorkflow)
	r.Post("/workflows/{id}/runs", s.handleStartWorkflowRun)
	r.Get("/workflows/{id}/runs", s.handleListWorkflowRunsByWorkflow)
	r.Get("/workflow-runs", s.handleListWorkflowRuns)
	r.Get("/workflow-runs/{id}", s.handleGetWorkflowRun)
	r.Post("/workflow-runs/{id}/cancel", s.handleCancelWorkflowRun)

	// --- 4G: Webhooks ---
	r.Get("/webhooks", s.handleListWebhooks)
	r.Post("/webhooks", s.handleCreateWebhook)
	r.Delete("/webhooks/{id}", s.handleDeleteWebhook)
	r.Post("/webhooks/{id}/rotate-secret", s.handleRotateWebhookSecret)
	r.Get("/webhooks/{id}/deliveries", s.handleListWebhookDeliveries)
	r.Post("/webhook-deliveries/{id}/redeliver", s.handleRedeliverWebhook)
}

// ==================== 4A: AUTH HANDLERS ====================

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if ok, _ := s.loginLimiter.Allow(); !ok {
		s.writeError(w, r, http.StatusTooManyRequests, "RATE_LIMITED", "too many auth requests; please retry shortly")
		return
	}
	var req struct {
		Email       string `json:"email"`
		Password    string `json:"password"`
		DisplayName string `json:"display_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_JSON", "malformed JSON")
		return
	}
	user, rawToken, sess, proj, err := s.authSvc.Register(r.Context(), req.Email, req.Password, req.DisplayName, r.UserAgent(), r.RemoteAddr)
	if err != nil {
		if errors.Is(err, auth.ErrEmailExists) {
			s.writeError(w, r, http.StatusConflict, "EMAIL_EXISTS", err.Error())
			return
		}
		s.writeError(w, r, http.StatusUnprocessableEntity, "REGISTRATION_FAILED", err.Error())
		return
	}
	s.setSessionCookie(w, rawToken, sess.ExpiresAt)
	s.writeJSON(w, http.StatusCreated, map[string]any{
		"user":            user,
		"csrf_token":      sess.CSRFToken,
		"default_project": proj,
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if ok, _ := s.loginLimiter.Allow(); !ok {
		s.writeError(w, r, http.StatusTooManyRequests, "RATE_LIMITED", "too many login attempts; please wait")
		return
	}
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_JSON", "malformed JSON")
		return
	}
	user, rawToken, sess, err := s.authSvc.Login(r.Context(), req.Email, req.Password, r.UserAgent(), r.RemoteAddr)
	if err != nil {
		s.writeError(w, r, http.StatusUnauthorized, "INVALID_CREDENTIALS", "invalid email or password")
		return
	}
	s.setSessionCookie(w, rawToken, sess.ExpiresAt)
	orgs, _ := s.authSvc.ListUserOrganizations(r.Context(), user.ID)
	projects, _ := s.authSvc.ListUserProjects(r.Context(), user.ID)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"user":          user,
		"csrf_token":    sess.CSRFToken,
		"organizations": orgs,
		"projects":      projects,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if p := principalFromCtx(r.Context()); p != nil && p.User != nil && p.SessionID != nil {
		_ = s.authSvc.RevokeSession(r.Context(), p.User.ID, *p.SessionID)
	}
	s.clearSessionCookie(w)
	s.writeJSON(w, http.StatusOK, map[string]any{"logged_out": true})
}

func (s *Server) handleLogoutAll(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, "")
	if p == nil || p.User == nil {
		return
	}
	_ = s.authSvc.RevokeAllSessions(r.Context(), p.User.ID)
	s.clearSessionCookie(w)
	s.writeJSON(w, http.StatusOK, map[string]any{"logged_out_all": true})
}

func (s *Server) handleAuthMe(w http.ResponseWriter, r *http.Request) {
	p := principalFromCtx(r.Context())
	if p == nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"authenticated": false})
		return
	}
	if p.AuthMethod == "api_key" {
		s.writeJSON(w, http.StatusOK, map[string]any{
			"authenticated":   true,
			"auth_method":     "api_key",
			"api_key":         p.APIKey,
			"project_id":      p.ProjectID,
			"organization_id": p.OrganizationID,
			"scopes":          p.Scopes,
		})
		return
	}
	orgs, _ := s.authSvc.ListUserOrganizations(r.Context(), p.User.ID)
	projects, _ := s.authSvc.ListUserProjects(r.Context(), p.User.ID)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"auth_method":   "session",
		"user":          p.User,
		"csrf_token":    p.CSRFToken,
		"active_project": map[string]any{
			"id":              p.ProjectID,
			"organization_id": p.OrganizationID,
			"role":            p.Role,
		},
		"organizations": orgs,
		"projects":      projects,
	})
}

func (s *Server) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, "")
	if p == nil || p.User == nil {
		return
	}
	var req struct {
		DisplayName     string  `json:"display_name"`
		AvatarURL       *string `json:"avatar_url"`
		ThemePreference string  `json:"theme_preference"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_JSON", "malformed JSON")
		return
	}
	u, err := s.authSvc.UpdateProfile(r.Context(), p.User.ID, req.DisplayName, req.AvatarURL, req.ThemePreference)
	if err != nil {
		s.writeError(w, r, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, u)
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, "")
	if p == nil || p.User == nil {
		return
	}
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_JSON", "malformed JSON")
		return
	}
	if err := s.authSvc.ChangePassword(r.Context(), p.User.ID, req.CurrentPassword, req.NewPassword, r.RemoteAddr); err != nil {
		s.writeError(w, r, http.StatusUnprocessableEntity, "PASSWORD_CHANGE_FAILED", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"updated": true})
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, "")
	if p == nil || p.User == nil || p.SessionID == nil {
		return
	}
	items, err := s.authSvc.ListSessions(r.Context(), p.User.ID, *p.SessionID)
	if err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleRevokeSession(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, "")
	if p == nil || p.User == nil {
		return
	}
	sessID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_ID", "invalid session id")
		return
	}
	if err := s.authSvc.RevokeSession(r.Context(), p.User.ID, sessID); err != nil {
		s.writeError(w, r, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"revoked": true})
}

// ==================== 4A & 4B: ORGS, PROJECTS, API KEYS, AUDIT ====================

func (s *Server) handleListOrganizations(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, "")
	if p == nil || p.User == nil {
		return
	}
	items, err := s.authSvc.ListUserOrganizations(r.Context(), p.User.ID)
	if err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateOrganization(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, "")
	if p == nil || p.User == nil {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_JSON", "malformed JSON")
		return
	}
	org, proj, err := s.authSvc.CreateOrganization(r.Context(), p.User.ID, req.Name, r.RemoteAddr)
	if err != nil {
		s.writeError(w, r, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err.Error())
		return
	}
	s.writeJSON(w, http.StatusCreated, map[string]any{"organization": org, "default_project": proj})
}

func (s *Server) handleListOrgMembers(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, "")
	if p == nil || p.User == nil {
		return
	}
	orgID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_ID", "invalid organization id")
		return
	}
	items, err := s.authSvc.ListOrgMembers(r.Context(), p.User.ID, orgID)
	if err != nil {
		s.writeError(w, r, http.StatusForbidden, "FORBIDDEN", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleAddOrgMember(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, "")
	if p == nil || p.User == nil {
		return
	}
	orgID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_ID", "invalid organization id")
		return
	}
	var req struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_JSON", "malformed JSON")
		return
	}
	res, err := s.authSvc.AddOrInviteMember(r.Context(), p.User.ID, orgID, req.Email, req.Role, r.RemoteAddr)
	if err != nil {
		status := http.StatusUnprocessableEntity
		if errors.Is(err, auth.ErrForbidden) {
			status = http.StatusForbidden
		}
		s.writeError(w, r, status, "MEMBER_ADD_FAILED", err.Error())
		return
	}
	s.writeJSON(w, http.StatusCreated, map[string]any{"status": res})
}

func (s *Server) handleRemoveOrgMember(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, "")
	if p == nil || p.User == nil {
		return
	}
	orgID, err1 := uuid.Parse(chi.URLParam(r, "id"))
	targetID, err2 := uuid.Parse(chi.URLParam(r, "userID"))
	if err1 != nil || err2 != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_ID", "invalid UUID")
		return
	}
	if err := s.authSvc.RemoveMember(r.Context(), p.User.ID, orgID, targetID, r.RemoteAddr); err != nil {
		s.writeError(w, r, http.StatusForbidden, "FORBIDDEN", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"removed": true})
}

func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, "")
	if p == nil {
		return
	}
	if p.AuthMethod == "api_key" {
		s.writeJSON(w, http.StatusOK, map[string]any{"items": []map[string]any{{"id": p.ProjectID, "organization_id": p.OrganizationID}}})
		return
	}
	items, err := s.authSvc.ListUserProjects(r.Context(), p.User.ID)
	if err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, "")
	if p == nil || p.User == nil {
		return
	}
	var req struct {
		OrganizationID string `json:"organization_id"`
		Name           string `json:"name"`
		Description    string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_JSON", "malformed JSON")
		return
	}
	orgID := p.OrganizationID
	if req.OrganizationID != "" {
		parsed, err := uuid.Parse(req.OrganizationID)
		if err != nil {
			s.writeError(w, r, http.StatusBadRequest, "INVALID_ORG_ID", "invalid organization_id")
			return
		}
		orgID = parsed
	}
	proj, err := s.authSvc.CreateProject(r.Context(), p.User.ID, orgID, req.Name, req.Description, r.RemoteAddr)
	if err != nil {
		status := http.StatusUnprocessableEntity
		if errors.Is(err, auth.ErrForbidden) {
			status = http.StatusForbidden
		}
		s.writeError(w, r, status, "PROJECT_CREATE_FAILED", err.Error())
		return
	}
	s.writeJSON(w, http.StatusCreated, proj)
}

func (s *Server) handleUpdateProject(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, "")
	if p == nil || p.User == nil {
		return
	}
	projID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_ID", "invalid project id")
		return
	}
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Archive     bool   `json:"archive"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_JSON", "malformed JSON")
		return
	}
	proj, err := s.authSvc.UpdateProject(r.Context(), p.User.ID, projID, req.Name, req.Description, req.Archive, r.RemoteAddr)
	if err != nil {
		s.writeError(w, r, http.StatusForbidden, "FORBIDDEN", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, proj)
}

func (s *Server) handleListAPIKeys(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, "")
	if p == nil || p.User == nil {
		return
	}
	projID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_ID", "invalid project id")
		return
	}
	items, err := s.authSvc.ListAPIKeys(r.Context(), p.User.ID, projID)
	if err != nil {
		s.writeError(w, r, http.StatusForbidden, "FORBIDDEN", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items, "available_scopes": auth.AllAPIKeyScopes})
}

func (s *Server) handleCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, "")
	if p == nil || p.User == nil {
		return
	}
	projID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_ID", "invalid project id")
		return
	}
	var req struct {
		Name          string   `json:"name"`
		Scopes        []string `json:"scopes"`
		ExpiresInDays *int     `json:"expires_in_days"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_JSON", "malformed JSON")
		return
	}
	key, secret, err := s.authSvc.CreateAPIKey(r.Context(), p.User.ID, projID, req.Name, req.Scopes, req.ExpiresInDays, r.RemoteAddr)
	if err != nil {
		status := http.StatusUnprocessableEntity
		if errors.Is(err, auth.ErrForbidden) {
			status = http.StatusForbidden
		}
		s.writeError(w, r, status, "API_KEY_CREATE_FAILED", err.Error())
		return
	}
	s.writeJSON(w, http.StatusCreated, map[string]any{
		"api_key": key,
		"secret":  secret, // Displayed ONCE and never retrievable again
	})
}

func (s *Server) handleRevokeAPIKey(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, "")
	if p == nil || p.User == nil {
		return
	}
	projID, err1 := uuid.Parse(chi.URLParam(r, "id"))
	keyID, err2 := uuid.Parse(chi.URLParam(r, "keyID"))
	if err1 != nil || err2 != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_ID", "invalid UUID")
		return
	}
	if err := s.authSvc.RevokeAPIKey(r.Context(), p.User.ID, projID, keyID, r.RemoteAddr); err != nil {
		s.writeError(w, r, http.StatusForbidden, "FORBIDDEN", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"revoked": true})
}

func (s *Server) handleListAuditLogs(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, "")
	if p == nil || p.User == nil {
		return
	}
	projID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_ID", "invalid project id")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := s.authSvc.ListAuditLogs(r.Context(), p.User.ID, projID, limit)
	if err != nil {
		s.writeError(w, r, http.StatusForbidden, "FORBIDDEN", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// ==================== 4C: SCHEDULES ====================

func (s *Server) handleListSchedules(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, auth.PermSchedulesRead)
	if p == nil {
		return
	}
	items, err := s.schedSvc.ListSchedules(r.Context(), p.ProjectID)
	if err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateSchedule(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, auth.PermSchedulesWrite)
	if p == nil {
		return
	}
	var req struct {
		Name             string          `json:"name"`
		Description      string          `json:"description"`
		ScheduleKind     string          `json:"schedule_kind"`
		CronExpression   string          `json:"cron_expression"`
		IntervalSeconds  int32           `json:"interval_seconds"`
		RunAt            *time.Time      `json:"run_at"`
		Timezone         string          `json:"timezone"`
		TargetKind       string          `json:"target_kind"`
		JobType          string          `json:"job_type"`
		WorkflowID       *uuid.UUID      `json:"workflow_id"`
		Payload          json.RawMessage `json:"payload"`
		InputArtifactID  *uuid.UUID      `json:"input_artifact_id"`
		Priority         int32           `json:"priority"`
		RequestedRuntime string          `json:"requested_runtime"`
		MissedRunPolicy  string          `json:"missed_run_policy"`
		OverlapPolicy    string          `json:"overlap_policy"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_JSON", "malformed JSON")
		return
	}
	var actorID *uuid.UUID
	if p.User != nil {
		actorID = &p.User.ID
	}
	sc, err := s.schedSvc.CreateSchedule(r.Context(), scheduler.CreateScheduleInput{
		ProjectID:        p.ProjectID,
		CreatedBy:        actorID,
		Name:             req.Name,
		Description:      req.Description,
		ScheduleKind:     req.ScheduleKind,
		CronExpression:   req.CronExpression,
		IntervalSeconds:  req.IntervalSeconds,
		RunAt:            req.RunAt,
		Timezone:         req.Timezone,
		TargetKind:       req.TargetKind,
		JobType:          req.JobType,
		WorkflowID:       req.WorkflowID,
		Payload:          req.Payload,
		InputArtifactID:  req.InputArtifactID,
		Priority:         req.Priority,
		RequestedRuntime: req.RequestedRuntime,
		MissedRunPolicy:  req.MissedRunPolicy,
		OverlapPolicy:    req.OverlapPolicy,
	})
	if err != nil {
		s.writeError(w, r, http.StatusUnprocessableEntity, "SCHEDULE_INVALID", err.Error())
		return
	}
	s.authSvc.RecordAuditLog(r.Context(), &p.OrganizationID, &p.ProjectID, actorID, nil, "schedule.created", "schedule", sc.ID.String(), map[string]any{"name": sc.Name}, r.RemoteAddr)
	s.writeJSON(w, http.StatusCreated, sc)
}

func (s *Server) handlePreviewSchedule(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ScheduleKind    string     `json:"schedule_kind"`
		CronExpression  string     `json:"cron_expression"`
		IntervalSeconds int32      `json:"interval_seconds"`
		RunAt           *time.Time `json:"run_at"`
		Timezone        string     `json:"timezone"`
		Count           int        `json:"count"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_JSON", "malformed JSON")
		return
	}
	times, err := scheduler.PreviewNextRuns(req.ScheduleKind, req.CronExpression, req.IntervalSeconds, req.RunAt, req.Timezone, time.Now().UTC(), req.Count)
	if err != nil {
		s.writeError(w, r, http.StatusUnprocessableEntity, "INVALID_SCHEDULE", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"next_runs": times})
}

func (s *Server) handleGetSchedule(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, auth.PermSchedulesRead)
	if p == nil {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_ID", "invalid schedule id")
		return
	}
	sc, err := s.schedSvc.GetSchedule(r.Context(), p.ProjectID, id)
	if err != nil {
		s.writeError(w, r, http.StatusNotFound, "NOT_FOUND", "schedule not found")
		return
	}
	s.writeJSON(w, http.StatusOK, sc)
}

func (s *Server) handleDeleteSchedule(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, auth.PermSchedulesWrite)
	if p == nil {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_ID", "invalid schedule id")
		return
	}
	_ = s.schedSvc.DeleteSchedule(r.Context(), p.ProjectID, id)
	s.writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handlePauseSchedule(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, auth.PermSchedulesWrite)
	if p == nil {
		return
	}
	id, _ := uuid.Parse(chi.URLParam(r, "id"))
	sc, err := s.schedSvc.SetPaused(r.Context(), p.ProjectID, id, true)
	if err != nil {
		s.writeError(w, r, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, sc)
}

func (s *Server) handleResumeSchedule(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, auth.PermSchedulesWrite)
	if p == nil {
		return
	}
	id, _ := uuid.Parse(chi.URLParam(r, "id"))
	sc, err := s.schedSvc.SetPaused(r.Context(), p.ProjectID, id, false)
	if err != nil {
		s.writeError(w, r, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, sc)
}

func (s *Server) handleTriggerSchedule(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, auth.PermSchedulesWrite)
	if p == nil {
		return
	}
	id, _ := uuid.Parse(chi.URLParam(r, "id"))
	run, err := s.schedSvc.TriggerManual(r.Context(), p.ProjectID, id)
	if err != nil {
		s.writeError(w, r, http.StatusUnprocessableEntity, "TRIGGER_FAILED", err.Error())
		return
	}
	s.writeJSON(w, http.StatusAccepted, run)
}

func (s *Server) handleListScheduleRuns(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, auth.PermSchedulesRead)
	if p == nil {
		return
	}
	id, _ := uuid.Parse(chi.URLParam(r, "id"))
	items, err := s.schedSvc.ListScheduleRuns(r.Context(), p.ProjectID, id, 30)
	if err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// ==================== 4D & 4E: WORKFLOWS ====================

func (s *Server) handleListWorkflows(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, auth.PermWorkflowsRead)
	if p == nil {
		return
	}
	items, err := s.wfEngine.ListWorkflows(r.Context(), p.ProjectID)
	if err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateWorkflow(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, auth.PermWorkflowsWrite)
	if p == nil {
		return
	}
	var req struct {
		Name           string               `json:"name"`
		Description    string               `json:"description"`
		MaxConcurrency int32                `json:"max_concurrency"`
		Definition     workflows.Definition `json:"definition"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_JSON", "malformed JSON")
		return
	}
	var actorID *uuid.UUID
	if p.User != nil {
		actorID = &p.User.ID
	}
	wf, err := s.wfEngine.CreateWorkflow(r.Context(), p.ProjectID, actorID, req.Name, req.Description, req.MaxConcurrency, req.Definition)
	if err != nil {
		s.writeError(w, r, http.StatusUnprocessableEntity, "WORKFLOW_INVALID", err.Error())
		return
	}
	s.writeJSON(w, http.StatusCreated, wf)
}

func (s *Server) handleValidateWorkflow(w http.ResponseWriter, r *http.Request) {
	var def workflows.Definition
	if err := json.NewDecoder(r.Body).Decode(&def); err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_JSON", "malformed JSON")
		return
	}
	order, err := workflows.ValidateDAG(def)
	if err != nil {
		s.writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"valid": false, "error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"valid": true, "topological_order": order})
}

func (s *Server) handleGetWorkflow(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, auth.PermWorkflowsRead)
	if p == nil {
		return
	}
	id, _ := uuid.Parse(chi.URLParam(r, "id"))
	wf, err := s.wfEngine.GetWorkflow(r.Context(), p.ProjectID, id)
	if err != nil {
		s.writeError(w, r, http.StatusNotFound, "NOT_FOUND", "workflow not found")
		return
	}
	s.writeJSON(w, http.StatusOK, wf)
}

func (s *Server) handleUpdateWorkflow(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, auth.PermWorkflowsWrite)
	if p == nil {
		return
	}
	id, _ := uuid.Parse(chi.URLParam(r, "id"))
	var req struct {
		Name           string               `json:"name"`
		Description    string               `json:"description"`
		MaxConcurrency int32                `json:"max_concurrency"`
		Definition     workflows.Definition `json:"definition"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_JSON", "malformed JSON")
		return
	}
	var actorID *uuid.UUID
	if p.User != nil {
		actorID = &p.User.ID
	}
	wf, err := s.wfEngine.UpdateWorkflow(r.Context(), p.ProjectID, id, actorID, req.Name, req.Description, req.MaxConcurrency, req.Definition)
	if err != nil {
		s.writeError(w, r, http.StatusUnprocessableEntity, "WORKFLOW_INVALID", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, wf)
}

func (s *Server) handleDeleteWorkflow(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, auth.PermWorkflowsWrite)
	if p == nil {
		return
	}
	id, _ := uuid.Parse(chi.URLParam(r, "id"))
	_ = s.wfEngine.DeleteWorkflow(r.Context(), p.ProjectID, id)
	s.writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleStartWorkflowRun(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, auth.PermWorkflowsRun)
	if p == nil {
		return
	}
	id, _ := uuid.Parse(chi.URLParam(r, "id"))
	var req struct {
		InputArtifactID *uuid.UUID      `json:"input_artifact_id"`
		InputParams     json.RawMessage `json:"input_params"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	triggeredBy := "api_key"
	if p.User != nil {
		triggeredBy = "user:" + p.User.Email
	}
	run, err := s.wfEngine.StartRun(r.Context(), p.ProjectID, id, req.InputArtifactID, req.InputParams, triggeredBy)
	if err != nil {
		s.writeError(w, r, http.StatusUnprocessableEntity, "WORKFLOW_RUN_FAILED", err.Error())
		return
	}
	s.writeJSON(w, http.StatusAccepted, run)
}

func (s *Server) handleListWorkflowRunsByWorkflow(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, auth.PermWorkflowsRead)
	if p == nil {
		return
	}
	id, _ := uuid.Parse(chi.URLParam(r, "id"))
	items, err := s.wfEngine.ListRuns(r.Context(), p.ProjectID, &id, 30)
	if err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleListWorkflowRuns(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, auth.PermWorkflowsRead)
	if p == nil {
		return
	}
	items, err := s.wfEngine.ListRuns(r.Context(), p.ProjectID, nil, 30)
	if err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleGetWorkflowRun(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, auth.PermWorkflowsRead)
	if p == nil {
		return
	}
	id, _ := uuid.Parse(chi.URLParam(r, "id"))
	run, err := s.wfEngine.GetRun(r.Context(), p.ProjectID, id)
	if err != nil {
		s.writeError(w, r, http.StatusNotFound, "NOT_FOUND", "workflow run not found")
		return
	}
	s.writeJSON(w, http.StatusOK, run)
}

func (s *Server) handleCancelWorkflowRun(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, auth.PermWorkflowsRun)
	if p == nil {
		return
	}
	id, _ := uuid.Parse(chi.URLParam(r, "id"))
	run, err := s.wfEngine.CancelRun(r.Context(), p.ProjectID, id)
	if err != nil {
		s.writeError(w, r, http.StatusUnprocessableEntity, "CANCEL_FAILED", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, run)
}

// ==================== 4G: WEBHOOKS ====================

func (s *Server) handleListWebhooks(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, auth.PermWebhooksRead)
	if p == nil {
		return
	}
	items, err := s.webhookSvc.ListWebhooks(r.Context(), p.ProjectID)
	if err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items, "supported_events": webhooks.SupportedEvents})
}

func (s *Server) handleCreateWebhook(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, auth.PermWebhooksWrite)
	if p == nil {
		return
	}
	var req struct {
		Name   string   `json:"name"`
		URL    string   `json:"url"`
		Events []string `json:"events"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_JSON", "malformed JSON")
		return
	}
	var actorID *uuid.UUID
	if p.User != nil {
		actorID = &p.User.ID
	}
	wh, secret, err := s.webhookSvc.CreateWebhook(r.Context(), p.ProjectID, actorID, req.Name, req.URL, req.Events)
	if err != nil {
		s.writeError(w, r, http.StatusUnprocessableEntity, "WEBHOOK_INVALID", err.Error())
		return
	}
	s.writeJSON(w, http.StatusCreated, map[string]any{"webhook": wh, "signing_secret": secret})
}

func (s *Server) handleDeleteWebhook(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, auth.PermWebhooksWrite)
	if p == nil {
		return
	}
	id, _ := uuid.Parse(chi.URLParam(r, "id"))
	_ = s.webhookSvc.DeleteWebhook(r.Context(), p.ProjectID, id)
	s.writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleRotateWebhookSecret(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, auth.PermWebhooksWrite)
	if p == nil {
		return
	}
	id, _ := uuid.Parse(chi.URLParam(r, "id"))
	secret, err := s.webhookSvc.RotateSecret(r.Context(), p.ProjectID, id)
	if err != nil {
		s.writeError(w, r, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"signing_secret": secret})
}

func (s *Server) handleListWebhookDeliveries(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, auth.PermWebhooksRead)
	if p == nil {
		return
	}
	id, _ := uuid.Parse(chi.URLParam(r, "id"))
	items, err := s.webhookSvc.ListDeliveries(r.Context(), p.ProjectID, id, 30)
	if err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleRedeliverWebhook(w http.ResponseWriter, r *http.Request) {
	p := s.requireAuth(w, r, auth.PermWebhooksWrite)
	if p == nil {
		return
	}
	id, _ := uuid.Parse(chi.URLParam(r, "id"))
	if err := s.webhookSvc.Redeliver(r.Context(), p.ProjectID, id); err != nil {
		s.writeError(w, r, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}
	s.writeJSON(w, http.StatusAccepted, map[string]any{"redelivering": true})
}
