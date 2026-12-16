package auth

const (
	RoleOwner     = "owner"
	RoleAdmin     = "admin"
	RoleDeveloper = "developer"
	RoleViewer    = "viewer"
)

const (
	PermJobsRead       = "jobs:read"
	PermJobsWrite      = "jobs:write"
	PermJobsCancel     = "jobs:cancel"
	PermArtifactsRead  = "artifacts:read"
	PermArtifactsWrite = "artifacts:write"
	PermWorkflowsRead  = "workflows:read"
	PermWorkflowsWrite = "workflows:write"
	PermWorkflowsRun   = "workflows:run"
	PermSchedulesRead  = "schedules:read"
	PermSchedulesWrite = "schedules:write"
	PermWebhooksRead   = "webhooks:read"
	PermWebhooksWrite  = "webhooks:write"
	PermAPIKeysManage  = "apikeys:manage"
	PermProjectManage  = "project:manage"
	PermOrgManage      = "org:manage"
	PermAuditRead      = "audit:read"
)

// AllAPIKeyScopes lists all assignable scopes for project API keys.
var AllAPIKeyScopes = []string{
	PermJobsRead,
	PermJobsWrite,
	PermJobsCancel,
	PermArtifactsRead,
	PermArtifactsWrite,
	PermWorkflowsRead,
	PermWorkflowsWrite,
	PermWorkflowsRun,
	PermSchedulesRead,
	PermSchedulesWrite,
	PermWebhooksRead,
	PermWebhooksWrite,
}

var rolePermissions = map[string]map[string]bool{
	RoleOwner: {
		PermJobsRead: true, PermJobsWrite: true, PermJobsCancel: true,
		PermArtifactsRead: true, PermArtifactsWrite: true,
		PermWorkflowsRead: true, PermWorkflowsWrite: true, PermWorkflowsRun: true,
		PermSchedulesRead: true, PermSchedulesWrite: true,
		PermWebhooksRead: true, PermWebhooksWrite: true,
		PermAPIKeysManage: true, PermProjectManage: true, PermOrgManage: true, PermAuditRead: true,
	},
	RoleAdmin: {
		PermJobsRead: true, PermJobsWrite: true, PermJobsCancel: true,
		PermArtifactsRead: true, PermArtifactsWrite: true,
		PermWorkflowsRead: true, PermWorkflowsWrite: true, PermWorkflowsRun: true,
		PermSchedulesRead: true, PermSchedulesWrite: true,
		PermWebhooksRead: true, PermWebhooksWrite: true,
		PermAPIKeysManage: true, PermProjectManage: true, PermAuditRead: true,
	},
	RoleDeveloper: {
		PermJobsRead: true, PermJobsWrite: true, PermJobsCancel: true,
		PermArtifactsRead: true, PermArtifactsWrite: true,
		PermWorkflowsRead: true, PermWorkflowsWrite: true, PermWorkflowsRun: true,
		PermSchedulesRead: true, PermSchedulesWrite: true,
		PermWebhooksRead: true,
	},
	RoleViewer: {
		PermJobsRead:      true,
		PermArtifactsRead: true,
		PermWorkflowsRead: true,
		PermSchedulesRead: true,
	},
}

func ValidRole(role string) bool {
	_, ok := rolePermissions[role]
	return ok
}

func RoleHasPermission(role, perm string) bool {
	perms, ok := rolePermissions[role]
	if !ok {
		return false
	}
	return perms[perm]
}

func ScopeAllows(scopes []string, perm string) bool {
	for _, s := range scopes {
		if s == "*" || s == perm {
			return true
		}
	}
	return false
}

func RoleRank(role string) int {
	switch role {
	case RoleOwner:
		return 4
	case RoleAdmin:
		return 3
	case RoleDeveloper:
		return 2
	case RoleViewer:
		return 1
	default:
		return 0
	}
}
