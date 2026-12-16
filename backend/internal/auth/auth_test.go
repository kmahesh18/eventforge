package auth

import "testing"

func TestArgon2idPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("EventForge-Phase4-Secret!")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	ok, err := VerifyPassword("EventForge-Phase4-Secret!", hash)
	if err != nil || !ok {
		t.Fatalf("expected password verification to succeed, ok=%v err=%v", ok, err)
	}
	ok, err = VerifyPassword("wrong-password", hash)
	if err != nil || ok {
		t.Fatalf("expected wrong password to fail verification")
	}
	if _, err := HashPassword("short"); err == nil {
		t.Fatalf("expected short password (<8 chars) to be rejected")
	}
}

func TestRBACPermissionMatrix(t *testing.T) {
	if !RoleHasPermission(RoleOwner, PermOrgManage) {
		t.Fatal("owner must have org:manage")
	}
	if RoleHasPermission(RoleAdmin, PermOrgManage) {
		t.Fatal("admin must not have org:manage")
	}
	if !RoleHasPermission(RoleDeveloper, PermJobsWrite) {
		t.Fatal("developer must have jobs:write")
	}
	if RoleHasPermission(RoleViewer, PermJobsWrite) {
		t.Fatal("viewer must not have jobs:write")
	}
	if !RoleHasPermission(RoleViewer, PermJobsRead) {
		t.Fatal("viewer must have jobs:read")
	}
	if !ScopeAllows([]string{PermJobsRead, PermJobsWrite}, PermJobsWrite) {
		t.Fatal("scope slice should allow jobs:write")
	}
	if ScopeAllows([]string{PermJobsRead}, PermJobsCancel) {
		t.Fatal("read-only scope must not allow jobs:cancel")
	}
}
