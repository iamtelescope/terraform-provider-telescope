package access

import (
	"errors"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/iamtelescope/telescope/api/client"
	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"
)

func TestParseResource(t *testing.T) {
	for _, tc := range []struct {
		in, kind, name string
		bad            bool
	}{
		{in: "global", kind: "global"},
		{in: "connection/prod", kind: "connection", name: "prod"},
		{in: "source/app-logs", kind: "source", name: "app-logs"},
		{in: "service_account/ci", kind: "service_account", name: "ci"},
		{in: "global/x", bad: true},
		{in: "connection", bad: true},
		{in: "connection/", bad: true},
		{in: "cluster/prod", bad: true},
		{in: "", bad: true},
	} {
		kind, name, err := parseResource(tc.in)
		if tc.bad {
			if err == nil {
				t.Errorf("parseResource(%q): no error", tc.in)
			}
			continue
		}
		if err != nil || kind != tc.kind || name != tc.name {
			t.Errorf("parseResource(%q) = %q, %q, %v", tc.in, kind, name, err)
		}
		if got := resourceID(kind, name); got != tc.in {
			t.Errorf("resourceID(%q, %q) = %q, want %q", kind, name, got, tc.in)
		}
	}
}

func TestParseSubject(t *testing.T) {
	for _, tc := range []struct {
		in      string
		allowed []string
		bad     bool
	}{
		{in: "user/alice", allowed: subjectKinds},
		{in: "group/ops", allowed: subjectKinds},
		{in: "service_account/ci", allowed: memberKinds},
		{in: "group/ops", allowed: memberKinds, bad: true},
		{in: "user/", allowed: subjectKinds, bad: true},
		{in: "alice", allowed: subjectKinds, bad: true},
		{in: "robot/x", allowed: subjectKinds, bad: true},
	} {
		kind, name, err := parseSubject(tc.in, tc.allowed)
		if tc.bad {
			if err == nil {
				t.Errorf("parseSubject(%q): no error", tc.in)
			}
			continue
		}
		if err != nil || subjectID(kind, name) != tc.in {
			t.Errorf("parseSubject(%q) = %q, %q, %v", tc.in, kind, name, err)
		}
	}
}

func TestParseBindingID(t *testing.T) {
	for _, id := range []string{
		"connection/prod/user/alice/tlsc-viewer",
		"global/group/ops/tlsc-auditor",
		"service_account/ci/service_account/deployer/tlsc-owner",
		"connection/prod/user/corp/alice/tlsc-viewer",
	} {
		m, err := parseBindingID(id)
		if err != nil {
			t.Fatalf("parseBindingID(%q): %v", id, err)
		}
		got := bindingID(m.ResourceKind.ValueString(), optionalName(m.ResourceName), m.SubjectKind.ValueString(), m.SubjectName.ValueString(), m.Role.ValueString())
		if got != id {
			t.Errorf("round trip of %q gave %q", id, got)
		}
	}
	if m, _ := parseBindingID("global/group/ops/tlsc-auditor"); !m.ResourceName.IsNull() {
		t.Errorf("a global resource must have a null resource_name, got %v", m.ResourceName)
	}
	for _, id := range []string{
		"connection/user/alice",
		"global/x/user/alice/tlsc-viewer",
		"connection/prod/robot/alice/tlsc-viewer",
		"connection/prod/user/alice",
		"connection/prod/user/alice/",
	} {
		if _, err := parseBindingID(id); err == nil {
			t.Errorf("parseBindingID(%q): no error", id)
		}
	}
}

func TestPlanBlocking(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"loses access", &client.Error{Code: codes.FailedPrecondition, Reason: telescopev1.ErrorReason_LOSES_ACCESS}, true},
		{"oidc group", &client.Error{Code: codes.FailedPrecondition, Reason: telescopev1.ErrorReason_OIDC_MANAGED_GROUP}, true},
		{"revision", &client.Error{Code: codes.Aborted, Reason: telescopev1.ErrorReason_REVISION_MISMATCH}, true},
		{"denied", &client.Error{Code: codes.PermissionDenied}, true},
		{"unavailable", &client.Error{Code: codes.Unavailable}, true},
		{"not found", &client.Error{Code: codes.NotFound}, false},
		{"invalid", &client.Error{Code: codes.InvalidArgument}, false},
		{"precondition", &client.Error{Code: codes.FailedPrecondition}, false},
		{"not a client error", errors.New("boom"), true},
	} {
		if got := planBlocking(tc.err); got != tc.want {
			t.Errorf("%s: planBlocking = %v, want %v", tc.name, got, tc.want)
		}
	}
}
