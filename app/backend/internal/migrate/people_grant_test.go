package migrate

import (
	"slices"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// An admin's import gives only the permissions that admin holds, and says
// which were held back; the owner's gives them all.
func TestImportGivesOnlyHeldPermissions(t *testing.T) {
	t.Parallel()
	s := &Snapshot{Kind: Seerr, Users: []User{{SourceID: 2, Name: "sam", Permissions: []string{"REQUEST", "MANAGE_REQUESTS", "AUTO_APPROVE"}}}}
	perms := func(ch Choices) ([]string, bool) {
		p := BuildPlan([]Input{{1, s}}, ch)
		held := slices.ContainsFunc(p.NotMoved, func(n NotMoved) bool {
			return n.Why == "you don't have this permission yourself, so it is not given"
		})
		for _, g := range p.Groups {
			for _, it := range g.Items {
				if it.Person != nil {
					return it.Person.Perms, held
				}
			}
		}
		t.Fatal("no person in the plan")
		return nil, false
	}
	if got, held := perms(Choices{}); !slices.Contains(got, "approve") || !slices.Contains(got, "auto_approve") || held {
		t.Fatalf("owner: %v held %v", got, held)
	}
	if got, held := perms(Choices{Limited: true, Grant: []string{"ask"}}); !slices.Equal(got, []string{"ask"}) || !held {
		t.Fatalf("admin: %v held %v", got, held)
	}
}

// An admin who may ask for everything may give a part of it, as on the People
// page; one who holds only a part gives only that part.
func TestAdminImportGivesThePartsOfAsking(t *testing.T) {
	t.Parallel()
	s := &Snapshot{Kind: Seerr, Users: []User{{SourceID: 2, Name: "sam", Permissions: []string{"REQUEST_TV"}}}}
	for held, want := range map[webserver.Perm][]string{
		webserver.PermAsk:       {"ask_shows"},
		webserver.PermAskShows:  {"ask_shows"},
		webserver.PermAskMovies: {},
	} {
		by := webserver.Caller{Role: webserver.RoleAdmin, Perms: []webserver.Perm{held}}
		p := BuildPlan([]Input{{1, s}}, Choices{Limited: true, Grant: grantOf(by)})
		if got := item(t, p, GroupPeople, "person:seerr:2").Person.Perms; !slices.Equal(got, want) {
			t.Errorf("admin with %s gives %v, want %v", held, got, want)
		}
	}
}
