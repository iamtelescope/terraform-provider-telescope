package shared

import (
	"errors"
	"iter"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/iamtelescope/telescope/api/client"
	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"
)

func TestExplain(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{&client.Error{Code: codes.Aborted, Reason: telescopev1.ErrorReason_ETAG_MISMATCH}, "Run terraform plan again"},
		{&client.Error{Code: codes.Aborted, Reason: telescopev1.ErrorReason_REVISION_MISMATCH}, "Run terraform plan again"},
		{&client.Error{Code: codes.InvalidArgument, Reason: telescopev1.ErrorReason_ALREADY_EXISTS}, "terraform import"},
		{&client.Error{Code: codes.AlreadyExists}, "terraform import"},
		{&client.Error{Code: codes.FailedPrecondition, Reason: telescopev1.ErrorReason_MANAGED_ELSEWHERE, Metadata: map[string]string{"manager": "pulumi"}}, `"pulumi"`},
		{&client.Error{Code: codes.NotFound}, "no right to read it"},
		{&client.Error{Code: codes.Unauthenticated}, "TELESCOPE_TOKEN"},
		{&client.Error{Code: codes.InvalidArgument, Fields: map[string]string{"b": "is wrong", "a": "is empty"}}, "a: is empty; b: is wrong"},
		{errors.New("plain"), "plain"},
	}
	for _, c := range cases {
		summary, detail := Explain("do it", c.err)
		if summary != "Cannot do it" {
			t.Errorf("summary %q", summary)
		}
		if !strings.Contains(detail, c.want) {
			t.Errorf("%v: detail %q does not say %q", c.err, detail, c.want)
		}
	}
}

func TestGone(t *testing.T) {
	if !Gone(&client.Error{Code: codes.NotFound}) {
		t.Error("NOT_FOUND is gone")
	}
	if Gone(&client.Error{Code: codes.PermissionDenied}) {
		t.Error("PERMISSION_DENIED is not gone")
	}
}

func TestCollectRefusesAPartialList(t *testing.T) {
	var seq iter.Seq2[int, error] = func(yield func(int, error) bool) {
		if !yield(1, nil) {
			return
		}
		yield(0, &client.Error{Code: codes.Unavailable})
	}
	if got, err := Collect(seq); err == nil || got != nil {
		t.Fatalf("got %v, %v; want an error and nothing", got, err)
	}
	var whole iter.Seq2[int, error] = func(yield func(int, error) bool) {
		for i := range 3 {
			if !yield(i, nil) {
				return
			}
		}
	}
	got, err := Collect(whole)
	if err != nil || len(got) != 3 {
		t.Fatalf("got %v, %v", got, err)
	}
}
