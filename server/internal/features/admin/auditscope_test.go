package admin

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/maxb1906/regie/server/internal/rbac"
)

func TestAuditScope(t *testing.T) {

	admin := httptest.NewRequest("GET", "/api/audit", nil)
	admin = admin.WithContext(rbac.With(admin.Context(), &rbac.Principal{UserID: "a", Role: "admin", Permissions: []string{"*"}}))
	if auditScope(admin) != nil {
		t.Fatal("un administrateur ne doit pas être restreint")
	}

	all := httptest.NewRequest("GET", "/api/audit", nil)
	all = all.WithContext(rbac.With(all.Context(), &rbac.Principal{UserID: "b", Role: "technician", AllGroups: true}))
	if auditScope(all) != nil {
		t.Fatal("un compte sans restriction de groupe ne doit pas être restreint")
	}

	tech := httptest.NewRequest("GET", "/api/audit", nil)
	tech = tech.WithContext(rbac.With(tech.Context(), &rbac.Principal{UserID: "u-42", Role: "technician", GroupIDs: []string{"g1"}}))
	f := auditScope(tech)
	if f == nil {
		t.Fatal("un technicien limité doit être restreint")
	}
	args := []any{"filtre-existant"}
	cond := f(&args)
	if !strings.Contains(cond, "$2") || !strings.Contains(cond, "$3") {
		t.Fatalf("numérotation des paramètres incorrecte : %s", cond)
	}
	if len(args) != 3 || args[2] != "u-42" {
		t.Fatalf("arguments inattendus : %#v", args)
	}
}
