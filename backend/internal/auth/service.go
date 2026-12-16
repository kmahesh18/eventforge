package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrEmailExists        = errors.New("an account with this email already exists")
	ErrSessionInvalid     = errors.New("session expired or revoked")
	ErrForbidden          = errors.New("permission denied")
	ErrNotFound           = errors.New("resource not found")
	ErrAPIKeyInvalid      = errors.New("invalid, expired, or revoked API key")
)

const SessionTTL = 7 * 24 * time.Hour

type User struct {
	ID              uuid.UUID `json:"id"`
	Email           string    `json:"email"`
	DisplayName     string    `json:"display_name"`
	AvatarURL       *string   `json:"avatar_url,omitempty"`
	ThemePreference string    `json:"theme_preference"`
	CreatedAt       time.Time `json:"created_at"`
}

type Session struct {
	ID         uuid.UUID  `json:"id"`
	UserID     uuid.UUID  `json:"user_id"`
	CSRFToken  string     `json:"csrf_token,omitempty"`
	UserAgent  string     `json:"user_agent"`
	IPAddress  string     `json:"ip_address"`
	ExpiresAt  time.Time  `json:"expires_at"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	LastSeenAt time.Time  `json:"last_seen_at"`
	Current    bool       `json:"current,omitempty"`
}

type Organization struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	Slug       string    `json:"slug"`
	IsPersonal bool      `json:"is_personal"`
	Role       string    `json:"role"`
	CreatedAt  time.Time `json:"created_at"`
}

type Project struct {
	ID             uuid.UUID       `json:"id"`
	OrganizationID uuid.UUID       `json:"organization_id"`
	Name           string          `json:"name"`
	Slug           string          `json:"slug"`
	Description    string          `json:"description"`
	Role           string          `json:"role"`
	Settings       json.RawMessage `json:"settings"`
	ArchivedAt     *time.Time      `json:"archived_at,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
}

type Member struct {
	UserID      uuid.UUID `json:"user_id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
	Role        string    `json:"role"`
	JoinedAt    time.Time `json:"joined_at"`
}

type APIKey struct {
	ID             uuid.UUID  `json:"id"`
	OrganizationID uuid.UUID  `json:"organization_id"`
	ProjectID      uuid.UUID  `json:"project_id"`
	Name           string     `json:"name"`
	KeyPrefix      string     `json:"key_prefix"`
	Scopes         []string   `json:"scopes"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
	RevokedAt      *time.Time `json:"revoked_at,omitempty"`
	LastUsedAt     *time.Time `json:"last_used_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

type AuditLog struct {
	ID             int64           `json:"id"`
	OrganizationID *uuid.UUID      `json:"organization_id,omitempty"`
	ProjectID      *uuid.UUID      `json:"project_id,omitempty"`
	ActorUserID    *uuid.UUID      `json:"actor_user_id,omitempty"`
	ActorAPIKeyID  *uuid.UUID      `json:"actor_api_key_id,omitempty"`
	Action         string          `json:"action"`
	ResourceType   string          `json:"resource_type"`
	ResourceID     string          `json:"resource_id"`
	Metadata       json.RawMessage `json:"metadata"`
	IPAddress      string          `json:"ip_address"`
	CreatedAt      time.Time       `json:"created_at"`
}

type Principal struct {
	AuthMethod     string // "session" | "api_key"
	User           *User
	SessionID      *uuid.UUID
	CSRFToken      string
	APIKey         *APIKey
	ProjectID      uuid.UUID
	OrganizationID uuid.UUID
	Role           string
	Scopes         []string
}

func (p *Principal) HasPermission(perm string) bool {
	if p == nil {
		return false
	}
	if p.AuthMethod == "api_key" {
		return ScopeAllows(p.Scopes, perm)
	}
	return RoleHasPermission(p.Role, perm)
}

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = slugRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		s = "workspace"
	}
	return s
}

func (s *Service) Register(ctx context.Context, email, password, displayName, ua, ip string) (User, string, Session, Project, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	displayName = strings.TrimSpace(displayName)
	if !strings.Contains(email, "@") || len(email) < 5 {
		return User{}, "", Session{}, Project{}, errors.New("valid email address is required")
	}
	if displayName == "" {
		displayName = strings.Split(email, "@")[0]
	}

	pwHash, err := HashPassword(password)
	if err != nil {
		return User{}, "", Session{}, Project{}, err
	}

	rawToken, err := GenerateRandomToken(32)
	if err != nil {
		return User{}, "", Session{}, Project{}, err
	}
	csrfToken, err := GenerateRandomToken(24)
	if err != nil {
		return User{}, "", Session{}, Project{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return User{}, "", Session{}, Project{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var user User
	err = tx.QueryRow(ctx, `
		INSERT INTO users (email, password_hash, display_name)
		VALUES ($1, $2, $3)
		RETURNING id, email, display_name, avatar_url, theme_preference, created_at
	`, email, pwHash, displayName).Scan(
		&user.ID, &user.Email, &user.DisplayName, &user.AvatarURL, &user.ThemePreference, &user.CreatedAt,
	)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") || strings.Contains(err.Error(), "unique") {
			return User{}, "", Session{}, Project{}, ErrEmailExists
		}
		return User{}, "", Session{}, Project{}, fmt.Errorf("create user: %w", err)
	}

	// Create personal organization + default project
	orgSlug := fmt.Sprintf("%s-%s", slugify(displayName), user.ID.String()[:6])
	var orgID uuid.UUID
	if err := tx.QueryRow(ctx, `
		INSERT INTO organizations (name, slug, is_personal, created_by)
		VALUES ($1, $2, TRUE, $3)
		RETURNING id
	`, fmt.Sprintf("%s's Workspace", displayName), orgSlug, user.ID).Scan(&orgID); err != nil {
		return User{}, "", Session{}, Project{}, fmt.Errorf("create personal org: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO organization_members (organization_id, user_id, role)
		VALUES ($1, $2, 'owner')
	`, orgID, user.ID); err != nil {
		return User{}, "", Session{}, Project{}, err
	}

	var proj Project
	if err := tx.QueryRow(ctx, `
		INSERT INTO projects (organization_id, name, slug, description, created_by)
		VALUES ($1, 'Default Project', 'default', 'Personal EventForge workspace project', $2)
		RETURNING id, organization_id, name, slug, description, settings, archived_at, created_at
	`, orgID, user.ID).Scan(
		&proj.ID, &proj.OrganizationID, &proj.Name, &proj.Slug, &proj.Description, &proj.Settings, &proj.ArchivedAt, &proj.CreatedAt,
	); err != nil {
		return User{}, "", Session{}, Project{}, fmt.Errorf("create default project: %w", err)
	}
	proj.Role = RoleOwner

	if _, err := tx.Exec(ctx, `
		INSERT INTO project_members (project_id, user_id, role)
		VALUES ($1, $2, 'owner')
	`, proj.ID, user.ID); err != nil {
		return User{}, "", Session{}, Project{}, err
	}

	var sess Session
	expiresAt := time.Now().UTC().Add(SessionTTL)
	if err := tx.QueryRow(ctx, `
		INSERT INTO sessions (user_id, token_hash, csrf_token, user_agent, ip_address, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, user_id, csrf_token, user_agent, ip_address, expires_at, revoked_at, created_at, last_seen_at
	`, user.ID, SHA256Hex(rawToken), csrfToken, ua, ip, expiresAt).Scan(
		&sess.ID, &sess.UserID, &sess.CSRFToken, &sess.UserAgent, &sess.IPAddress, &sess.ExpiresAt, &sess.RevokedAt, &sess.CreatedAt, &sess.LastSeenAt,
	); err != nil {
		return User{}, "", Session{}, Project{}, err
	}
	sess.Current = true

	_, _ = tx.Exec(ctx, `
		INSERT INTO audit_logs (organization_id, project_id, actor_user_id, action, resource_type, resource_id, ip_address)
		VALUES ($1, $2, $3, 'auth.register', 'user', $4, $5)
	`, orgID, proj.ID, user.ID, user.ID.String(), ip)

	if err := tx.Commit(ctx); err != nil {
		return User{}, "", Session{}, Project{}, err
	}
	return user, rawToken, sess, proj, nil
}

func (s *Service) Login(ctx context.Context, email, password, ua, ip string) (User, string, Session, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	var user User
	var pwHash string
	err := s.pool.QueryRow(ctx, `
		SELECT id, email, password_hash, display_name, avatar_url, theme_preference, created_at
		FROM users
		WHERE email = $1
	`, email).Scan(&user.ID, &user.Email, &pwHash, &user.DisplayName, &user.AvatarURL, &user.ThemePreference, &user.CreatedAt)
	if err != nil {
		// Perform dummy Argon2id verification to mitigate timing-based account enumeration.
		_, _ = VerifyPassword(password, "$argon2id$v=19$m=65536,t=2,p=4$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA")
		return User{}, "", Session{}, ErrInvalidCredentials
	}

	ok, err := VerifyPassword(password, pwHash)
	if err != nil || !ok {
		return User{}, "", Session{}, ErrInvalidCredentials
	}

	rawToken, err := GenerateRandomToken(32)
	if err != nil {
		return User{}, "", Session{}, err
	}
	csrfToken, err := GenerateRandomToken(24)
	if err != nil {
		return User{}, "", Session{}, err
	}

	var sess Session
	expiresAt := time.Now().UTC().Add(SessionTTL)
	if err := s.pool.QueryRow(ctx, `
		INSERT INTO sessions (user_id, token_hash, csrf_token, user_agent, ip_address, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, user_id, csrf_token, user_agent, ip_address, expires_at, revoked_at, created_at, last_seen_at
	`, user.ID, SHA256Hex(rawToken), csrfToken, ua, ip, expiresAt).Scan(
		&sess.ID, &sess.UserID, &sess.CSRFToken, &sess.UserAgent, &sess.IPAddress, &sess.ExpiresAt, &sess.RevokedAt, &sess.CreatedAt, &sess.LastSeenAt,
	); err != nil {
		return User{}, "", Session{}, err
	}
	sess.Current = true

	s.RecordAuditLog(ctx, nil, nil, &user.ID, nil, "auth.login", "session", sess.ID.String(), nil, ip)
	return user, rawToken, sess, nil
}

func (s *Service) ValidateSession(ctx context.Context, rawToken string) (User, Session, error) {
	if rawToken == "" {
		return User{}, Session{}, ErrSessionInvalid
	}
	var user User
	var sess Session
	err := s.pool.QueryRow(ctx, `
		SELECT
			u.id, u.email, u.display_name, u.avatar_url, u.theme_preference, u.created_at,
			s.id, s.user_id, s.csrf_token, s.user_agent, s.ip_address, s.expires_at, s.revoked_at, s.created_at, s.last_seen_at
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1
		  AND s.revoked_at IS NULL
		  AND s.expires_at > NOW()
	`, SHA256Hex(rawToken)).Scan(
		&user.ID, &user.Email, &user.DisplayName, &user.AvatarURL, &user.ThemePreference, &user.CreatedAt,
		&sess.ID, &sess.UserID, &sess.CSRFToken, &sess.UserAgent, &sess.IPAddress, &sess.ExpiresAt, &sess.RevokedAt, &sess.CreatedAt, &sess.LastSeenAt,
	)
	if err != nil {
		return User{}, Session{}, ErrSessionInvalid
	}
	_, _ = s.pool.Exec(ctx, `UPDATE sessions SET last_seen_at = NOW() WHERE id = $1`, sess.ID)
	sess.Current = true
	return user, sess, nil
}

func (s *Service) ListSessions(ctx context.Context, userID, currentSessionID uuid.UUID) ([]Session, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, user_agent, ip_address, expires_at, revoked_at, created_at, last_seen_at
		FROM sessions
		WHERE user_id = $1 AND revoked_at IS NULL AND expires_at > NOW()
		ORDER BY last_seen_at DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Session, 0)
	for rows.Next() {
		var se Session
		if err := rows.Scan(&se.ID, &se.UserID, &se.UserAgent, &se.IPAddress, &se.ExpiresAt, &se.RevokedAt, &se.CreatedAt, &se.LastSeenAt); err != nil {
			return nil, err
		}
		se.Current = se.ID == currentSessionID
		out = append(out, se)
	}
	return out, rows.Err()
}

func (s *Service) RevokeSession(ctx context.Context, userID, sessionID uuid.UUID) error {
	res, err := s.pool.Exec(ctx, `
		UPDATE sessions SET revoked_at = NOW()
		WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL
	`, sessionID, userID)
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Service) RevokeAllSessions(ctx context.Context, userID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `UPDATE sessions SET revoked_at = NOW() WHERE user_id = $1 AND revoked_at IS NULL`, userID)
	return err
}

func (s *Service) ChangePassword(ctx context.Context, userID uuid.UUID, currentPw, newPw, ip string) error {
	var pwHash string
	if err := s.pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE id = $1`, userID).Scan(&pwHash); err != nil {
		return ErrNotFound
	}
	ok, err := VerifyPassword(currentPw, pwHash)
	if err != nil || !ok {
		return ErrInvalidCredentials
	}
	newHash, err := HashPassword(newPw)
	if err != nil {
		return err
	}
	if _, err := s.pool.Exec(ctx, `UPDATE users SET password_hash = $2, updated_at = NOW() WHERE id = $1`, userID, newHash); err != nil {
		return err
	}
	s.RecordAuditLog(ctx, nil, nil, &userID, nil, "auth.password_changed", "user", userID.String(), nil, ip)
	return nil
}

func (s *Service) UpdateProfile(ctx context.Context, userID uuid.UUID, displayName string, avatarURL *string, theme string) (User, error) {
	if theme != "" && theme != "light" && theme != "dark" {
		return User{}, errors.New("theme_preference must be light or dark")
	}
	var u User
	err := s.pool.QueryRow(ctx, `
		UPDATE users
		SET display_name = COALESCE(NULLIF($2, ''), display_name),
		    avatar_url = COALESCE($3, avatar_url),
		    theme_preference = COALESCE(NULLIF($4, ''), theme_preference),
		    updated_at = NOW()
		WHERE id = $1
		RETURNING id, email, display_name, avatar_url, theme_preference, created_at
	`, userID, strings.TrimSpace(displayName), avatarURL, theme).Scan(
		&u.ID, &u.Email, &u.DisplayName, &u.AvatarURL, &u.ThemePreference, &u.CreatedAt,
	)
	return u, err
}

// --- Organizations & Multi-Tenant Projects ---

func (s *Service) ListUserOrganizations(ctx context.Context, userID uuid.UUID) ([]Organization, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT o.id, o.name, o.slug, o.is_personal, om.role, o.created_at
		FROM organizations o
		JOIN organization_members om ON om.organization_id = o.id
		WHERE om.user_id = $1
		ORDER BY o.is_personal DESC, o.created_at ASC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Organization, 0)
	for rows.Next() {
		var o Organization
		if err := rows.Scan(&o.ID, &o.Name, &o.Slug, &o.IsPersonal, &o.Role, &o.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *Service) CreateOrganization(ctx context.Context, userID uuid.UUID, name, ip string) (Organization, Project, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Organization{}, Project{}, errors.New("organization name is required")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Organization{}, Project{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	slug := fmt.Sprintf("%s-%s", slugify(name), uuid.New().String()[:6])
	var org Organization
	if err := tx.QueryRow(ctx, `
		INSERT INTO organizations (name, slug, is_personal, created_by)
		VALUES ($1, $2, FALSE, $3)
		RETURNING id, name, slug, is_personal, created_at
	`, name, slug, userID).Scan(&org.ID, &org.Name, &org.Slug, &org.IsPersonal, &org.CreatedAt); err != nil {
		return Organization{}, Project{}, err
	}
	org.Role = RoleOwner

	if _, err := tx.Exec(ctx, `INSERT INTO organization_members (organization_id, user_id, role) VALUES ($1, $2, 'owner')`, org.ID, userID); err != nil {
		return Organization{}, Project{}, err
	}

	var proj Project
	if err := tx.QueryRow(ctx, `
		INSERT INTO projects (organization_id, name, slug, description, created_by)
		VALUES ($1, 'Main Project', 'main', 'Primary project', $2)
		RETURNING id, organization_id, name, slug, description, settings, archived_at, created_at
	`, org.ID, userID).Scan(&proj.ID, &proj.OrganizationID, &proj.Name, &proj.Slug, &proj.Description, &proj.Settings, &proj.ArchivedAt, &proj.CreatedAt); err != nil {
		return Organization{}, Project{}, err
	}
	proj.Role = RoleOwner

	if _, err := tx.Exec(ctx, `INSERT INTO project_members (project_id, user_id, role) VALUES ($1, $2, 'owner')`, proj.ID, userID); err != nil {
		return Organization{}, Project{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return Organization{}, Project{}, err
	}
	s.RecordAuditLog(ctx, &org.ID, &proj.ID, &userID, nil, "org.created", "organization", org.ID.String(), nil, ip)
	return org, proj, nil
}

func (s *Service) ListUserProjects(ctx context.Context, userID uuid.UUID) ([]Project, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT ON (p.id)
			p.id, p.organization_id, p.name, p.slug, p.description,
			COALESCE(pm.role, om.role) AS role,
			p.settings, p.archived_at, p.created_at
		FROM projects p
		JOIN organization_members om ON om.organization_id = p.organization_id AND om.user_id = $1
		LEFT JOIN project_members pm ON pm.project_id = p.id AND pm.user_id = $1
		WHERE p.archived_at IS NULL
		ORDER BY p.id, p.created_at ASC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Project, 0)
	for rows.Next() {
		var p Project
		if err := rows.Scan(&p.ID, &p.OrganizationID, &p.Name, &p.Slug, &p.Description, &p.Role, &p.Settings, &p.ArchivedAt, &p.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Service) CreateProject(ctx context.Context, userID, orgID uuid.UUID, name, description, ip string) (Project, error) {
	orgRole, err := s.GetOrgRole(ctx, userID, orgID)
	if err != nil || !RoleHasPermission(orgRole, PermProjectManage) {
		return Project{}, ErrForbidden
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return Project{}, errors.New("project name is required")
	}
	slug := fmt.Sprintf("%s-%s", slugify(name), uuid.New().String()[:4])
	var p Project
	if err := s.pool.QueryRow(ctx, `
		INSERT INTO projects (organization_id, name, slug, description, created_by)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, organization_id, name, slug, description, settings, archived_at, created_at
	`, orgID, name, slug, strings.TrimSpace(description), userID).Scan(
		&p.ID, &p.OrganizationID, &p.Name, &p.Slug, &p.Description, &p.Settings, &p.ArchivedAt, &p.CreatedAt,
	); err != nil {
		return Project{}, err
	}
	_, _ = s.pool.Exec(ctx, `INSERT INTO project_members (project_id, user_id, role) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, p.ID, userID, orgRole)
	p.Role = orgRole
	s.RecordAuditLog(ctx, &orgID, &p.ID, &userID, nil, "project.created", "project", p.ID.String(), nil, ip)
	return p, nil
}

func (s *Service) UpdateProject(ctx context.Context, userID, projectID uuid.UUID, name, description string, archive bool, ip string) (Project, error) {
	role, orgID, err := s.ResolveProjectAccess(ctx, userID, projectID)
	if err != nil || !RoleHasPermission(role, PermProjectManage) {
		return Project{}, ErrForbidden
	}
	var p Project
	err = s.pool.QueryRow(ctx, `
		UPDATE projects
		SET name = COALESCE(NULLIF($2, ''), name),
		    description = COALESCE(NULLIF($3, ''), description),
		    archived_at = CASE WHEN $4 THEN NOW() ELSE archived_at END,
		    updated_at = NOW()
		WHERE id = $1
		RETURNING id, organization_id, name, slug, description, settings, archived_at, created_at
	`, projectID, strings.TrimSpace(name), strings.TrimSpace(description), archive).Scan(
		&p.ID, &p.OrganizationID, &p.Name, &p.Slug, &p.Description, &p.Settings, &p.ArchivedAt, &p.CreatedAt,
	)
	if err != nil {
		return Project{}, err
	}
	p.Role = role
	s.RecordAuditLog(ctx, &orgID, &p.ID, &userID, nil, "project.updated", "project", p.ID.String(), nil, ip)
	return p, nil
}

func (s *Service) GetOrgRole(ctx context.Context, userID, orgID uuid.UUID) (string, error) {
	var role string
	err := s.pool.QueryRow(ctx, `SELECT role FROM organization_members WHERE organization_id = $1 AND user_id = $2`, orgID, userID).Scan(&role)
	if err != nil {
		return "", ErrForbidden
	}
	return role, nil
}

func (s *Service) ResolveProjectAccess(ctx context.Context, userID, projectID uuid.UUID) (role string, orgID uuid.UUID, err error) {
	var pmRole, omRole *string
	err = s.pool.QueryRow(ctx, `
		SELECT p.organization_id, pm.role, om.role
		FROM projects p
		LEFT JOIN project_members pm ON pm.project_id = p.id AND pm.user_id = $2
		LEFT JOIN organization_members om ON om.organization_id = p.organization_id AND om.user_id = $2
		WHERE p.id = $1 AND p.archived_at IS NULL
	`, projectID, userID).Scan(&orgID, &pmRole, &omRole)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", uuid.Nil, ErrNotFound
		}
		return "", uuid.Nil, err
	}
	if pmRole == nil && omRole == nil {
		return "", uuid.Nil, ErrForbidden
	}
	// Take the higher privilege between org role and explicit project role.
	best := ""
	if omRole != nil {
		best = *omRole
	}
	if pmRole != nil && RoleRank(*pmRole) > RoleRank(best) {
		best = *pmRole
	}
	return best, orgID, nil
}

func (s *Service) ListOrgMembers(ctx context.Context, actorID, orgID uuid.UUID) ([]Member, error) {
	if _, err := s.GetOrgRole(ctx, actorID, orgID); err != nil {
		return nil, ErrForbidden
	}
	rows, err := s.pool.Query(ctx, `
		SELECT u.id, u.email, u.display_name, om.role, om.created_at
		FROM organization_members om
		JOIN users u ON u.id = om.user_id
		WHERE om.organization_id = $1
		ORDER BY om.created_at ASC
	`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Member, 0)
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.UserID, &m.Email, &m.DisplayName, &m.Role, &m.JoinedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Service) AddOrInviteMember(ctx context.Context, actorID, orgID uuid.UUID, email, role, ip string) (string, error) {
	actorRole, err := s.GetOrgRole(ctx, actorID, orgID)
	if err != nil || !RoleHasPermission(actorRole, PermOrgManage) {
		return "", ErrForbidden
	}
	if !ValidRole(role) {
		return "", errors.New("invalid role")
	}
	email = strings.ToLower(strings.TrimSpace(email))
	// If user already exists locally, add directly to org; otherwise create invitation token.
	var targetUserID uuid.UUID
	err = s.pool.QueryRow(ctx, `SELECT id FROM users WHERE email = $1`, email).Scan(&targetUserID)
	if err == nil {
		_, err = s.pool.Exec(ctx, `
			INSERT INTO organization_members (organization_id, user_id, role)
			VALUES ($1, $2, $3)
			ON CONFLICT (organization_id, user_id) DO UPDATE SET role = EXCLUDED.role
		`, orgID, targetUserID, role)
		if err != nil {
			return "", err
		}
		s.RecordAuditLog(ctx, &orgID, nil, &actorID, nil, "member.added", "user", targetUserID.String(), map[string]any{"role": role}, ip)
		return "added", nil
	}

	rawInvite, err := GenerateRandomToken(24)
	if err != nil {
		return "", err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO invitations (organization_id, email, role, token_hash, invited_by, expires_at)
		VALUES ($1, $2, $3, $4, $5, NOW() + INTERVAL '7 days')
	`, orgID, email, role, SHA256Hex(rawInvite), actorID)
	if err != nil {
		return "", err
	}
	s.RecordAuditLog(ctx, &orgID, nil, &actorID, nil, "member.invited", "invitation", email, map[string]any{"role": role}, ip)
	return rawInvite, nil
}

func (s *Service) RemoveMember(ctx context.Context, actorID, orgID, targetUserID uuid.UUID, ip string) error {
	actorRole, err := s.GetOrgRole(ctx, actorID, orgID)
	if err != nil || !RoleHasPermission(actorRole, PermOrgManage) {
		return ErrForbidden
	}
	if actorID == targetUserID {
		return errors.New("cannot remove yourself as owner")
	}
	_, err = s.pool.Exec(ctx, `DELETE FROM organization_members WHERE organization_id = $1 AND user_id = $2`, orgID, targetUserID)
	if err == nil {
		s.RecordAuditLog(ctx, &orgID, nil, &actorID, nil, "member.removed", "user", targetUserID.String(), nil, ip)
	}
	return err
}

// --- Scoped API Keys ---

func (s *Service) CreateAPIKey(ctx context.Context, userID, projectID uuid.UUID, name string, scopes []string, expiresInDays *int, ip string) (APIKey, string, error) {
	role, orgID, err := s.ResolveProjectAccess(ctx, userID, projectID)
	if err != nil || !RoleHasPermission(role, PermAPIKeysManage) {
		return APIKey{}, "", ErrForbidden
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return APIKey{}, "", errors.New("API key name is required")
	}
	if len(scopes) == 0 {
		scopes = []string{PermJobsRead, PermJobsWrite, PermArtifactsRead, PermArtifactsWrite}
	}

	prefixRand, err := GenerateRandomToken(6)
	if err != nil {
		return APIKey{}, "", err
	}
	secretRand, err := GenerateRandomToken(24)
	if err != nil {
		return APIKey{}, "", err
	}
	keyPrefix := "ef_live_" + prefixRand
	fullSecret := keyPrefix + "_" + secretRand

	var expiresAt *time.Time
	if expiresInDays != nil && *expiresInDays > 0 {
		t := time.Now().UTC().Add(time.Duration(*expiresInDays) * 24 * time.Hour)
		expiresAt = &t
	}

	var k APIKey
	err = s.pool.QueryRow(ctx, `
		INSERT INTO api_keys (organization_id, project_id, name, key_prefix, key_hash, scopes, created_by, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, organization_id, project_id, name, key_prefix, scopes, expires_at, revoked_at, last_used_at, created_at
	`, orgID, projectID, name, keyPrefix, SHA256Hex(fullSecret), scopes, userID, expiresAt).Scan(
		&k.ID, &k.OrganizationID, &k.ProjectID, &k.Name, &k.KeyPrefix, &k.Scopes, &k.ExpiresAt, &k.RevokedAt, &k.LastUsedAt, &k.CreatedAt,
	)
	if err != nil {
		return APIKey{}, "", err
	}
	s.RecordAuditLog(ctx, &orgID, &projectID, &userID, nil, "apikey.created", "api_key", k.ID.String(), map[string]any{"name": name, "scopes": scopes}, ip)
	return k, fullSecret, nil
}

func (s *Service) ListAPIKeys(ctx context.Context, userID, projectID uuid.UUID) ([]APIKey, error) {
	role, _, err := s.ResolveProjectAccess(ctx, userID, projectID)
	if err != nil || !RoleHasPermission(role, PermAPIKeysManage) {
		return nil, ErrForbidden
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, organization_id, project_id, name, key_prefix, scopes, expires_at, revoked_at, last_used_at, created_at
		FROM api_keys
		WHERE project_id = $1
		ORDER BY created_at DESC
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]APIKey, 0)
	for rows.Next() {
		var k APIKey
		if err := rows.Scan(&k.ID, &k.OrganizationID, &k.ProjectID, &k.Name, &k.KeyPrefix, &k.Scopes, &k.ExpiresAt, &k.RevokedAt, &k.LastUsedAt, &k.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Service) RevokeAPIKey(ctx context.Context, userID, projectID, keyID uuid.UUID, ip string) error {
	role, orgID, err := s.ResolveProjectAccess(ctx, userID, projectID)
	if err != nil || !RoleHasPermission(role, PermAPIKeysManage) {
		return ErrForbidden
	}
	res, err := s.pool.Exec(ctx, `
		UPDATE api_keys SET revoked_at = NOW()
		WHERE id = $1 AND project_id = $2 AND revoked_at IS NULL
	`, keyID, projectID)
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 {
		return ErrNotFound
	}
	s.RecordAuditLog(ctx, &orgID, &projectID, &userID, nil, "apikey.revoked", "api_key", keyID.String(), nil, ip)
	return nil
}

func (s *Service) AuthenticateAPIKey(ctx context.Context, rawKey string) (*APIKey, error) {
	rawKey = strings.TrimSpace(rawKey)
	if !strings.HasPrefix(rawKey, "ef_live_") {
		return nil, ErrAPIKeyInvalid
	}
	var k APIKey
	err := s.pool.QueryRow(ctx, `
		SELECT id, organization_id, project_id, name, key_prefix, scopes, expires_at, revoked_at, last_used_at, created_at
		FROM api_keys
		WHERE key_hash = $1
		  AND revoked_at IS NULL
		  AND (expires_at IS NULL OR expires_at > NOW())
	`, SHA256Hex(rawKey)).Scan(
		&k.ID, &k.OrganizationID, &k.ProjectID, &k.Name, &k.KeyPrefix, &k.Scopes, &k.ExpiresAt, &k.RevokedAt, &k.LastUsedAt, &k.CreatedAt,
	)
	if err != nil {
		return nil, ErrAPIKeyInvalid
	}
	_, _ = s.pool.Exec(ctx, `UPDATE api_keys SET last_used_at = NOW() WHERE id = $1`, k.ID)
	return &k, nil
}

// --- Audit Logs ---

func (s *Service) RecordAuditLog(
	ctx context.Context,
	orgID, projectID, actorUserID, actorAPIKeyID *uuid.UUID,
	action, resourceType, resourceID string,
	meta map[string]any,
	ip string,
) {
	rawMeta, _ := json.Marshal(meta)
	if len(rawMeta) == 0 || string(rawMeta) == "null" {
		rawMeta = []byte(`{}`)
	}
	_, _ = s.pool.Exec(ctx, `
		INSERT INTO audit_logs (organization_id, project_id, actor_user_id, actor_api_key_id, action, resource_type, resource_id, metadata, ip_address)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
	`, orgID, projectID, actorUserID, actorAPIKeyID, action, resourceType, resourceID, rawMeta, ip)
}

func (s *Service) ListAuditLogs(ctx context.Context, userID, projectID uuid.UUID, limit int) ([]AuditLog, error) {
	role, _, err := s.ResolveProjectAccess(ctx, userID, projectID)
	if err != nil || !RoleHasPermission(role, PermAuditRead) {
		return nil, ErrForbidden
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, organization_id, project_id, actor_user_id, actor_api_key_id, action, resource_type, resource_id, metadata, ip_address, created_at
		FROM audit_logs
		WHERE project_id = $1
		ORDER BY created_at DESC
		LIMIT $2
	`, projectID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AuditLog, 0)
	for rows.Next() {
		var a AuditLog
		if err := rows.Scan(&a.ID, &a.OrganizationID, &a.ProjectID, &a.ActorUserID, &a.ActorAPIKeyID, &a.Action, &a.ResourceType, &a.ResourceID, &a.Metadata, &a.IPAddress, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
