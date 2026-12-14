package project

import "testing"

func TestGroupAccessFollowsOnlyCurrentSources(t *testing.T) {
	reader := Group{Members: map[string]string{"person": "reader"}, Grants: map[string]string{"a": "editor", "b": "reader"}}
	editor := Group{Members: map[string]string{"person": "creator"}, Grants: map[string]string{"a": "editor", "b": "reader"}}
	for _, tc := range []struct {
		title, direct, project, subject, want string
		groups                                []Group
	}{
		{"active in two groups", "none", "a", "person", "editor", []Group{reader, editor}},
		{"limited on second project", "none", "b", "person", "reader", []Group{reader, editor}},
		{"remove editor group", "none", "a", "person", "reader", []Group{reader}},
		{"direct grant survives departure", "editor", "a", "person", "editor", nil},
		{"owner never downgraded", "owner", "a", "person", "owner", []Group{reader}},
		{"outside project", "none", "private", "person", "none", []Group{reader, editor}},
		{"outside group", "none", "a", "other", "none", []Group{reader, editor}},
		{"unknown role fails closed", "none", "a", "person", "none", []Group{{Members: map[string]string{"person": "owner"}, Grants: map[string]string{"a": "owner"}}}},
	} {
		t.Run(tc.title, func(t *testing.T) {
			if v := effectiveRole(tc.direct, tc.groups, tc.project, tc.subject); v != tc.want {
				t.Fatal(v)
			}
		})
	}
}

func TestDirectInvitationsAndDeparture(t *testing.T) {
	member, project, other, group := newID(), newID(), newID(), newID()
	direct := GroupRequest{Action: "direct", Member: member, ProjectID: project, ChangeID: newID(), Role: "editor"}
	leave := GroupRequest{Action: "member", Member: member, GroupID: group, Revision: 2, Role: "none", Revoke: map[string]string{project: "reader", other: "editor"}}
	if direct.validate() != nil || leave.validate() != nil {
		t.Fatal("valid scope rejected")
	}
	for _, bad := range []GroupRequest{
		{Action: "direct", Member: member, ProjectID: project, Role: "editor"},
		{Action: "direct", Member: member, ProjectID: project, ChangeID: newID(), Role: "creator"},
		{Action: "share", GroupID: group, Revision: 2, ProjectID: project, Role: "none", Revoke: leave.Revoke},
		{Action: "member", Member: member, GroupID: group, Revision: 2, Role: "editor", Revoke: leave.Revoke},
		{Action: "member", Member: member, GroupID: group, Revision: 2, Role: "none", Revoke: map[string]string{project: "owner"}},
		{Action: "list", Member: member},
	} {
		if bad.validate() == nil {
			t.Fatal("mixed authority accepted")
		}
	}
	g := Group{Grants: map[string]string{project: "editor"}}
	if ids := affectedProjects(g, leave.Revoke); len(ids) != 2 || ids[0] >= ids[1] {
		t.Fatal("recompute once per affected project")
	}
	svc := &Service{}
	principal := Principal{OrganizationID: newID(), SubjectID: member, RequestID: newID()}
	for _, r := range []GroupRequest{direct, leave} {
		if _, err := svc.Collaboration(t.Context(), principal, false, r); err != ErrForbidden {
			t.Fatal("member must not administer grants")
		}
	}
}
