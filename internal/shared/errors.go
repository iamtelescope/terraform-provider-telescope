package shared

import (
	"errors"
	"fmt"
	"iter"
	"sort"
	"strings"

	"google.golang.org/grpc/codes"

	"github.com/iamtelescope/telescope/api/client"
	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"
)

func Gone(err error) bool {
	return errors.Is(err, client.ErrNotFound)
}

func Explain(action string, err error) (summary, detail string) {
	summary = "Cannot " + action
	var e *client.Error
	if !errors.As(err, &e) {
		return summary, err.Error()
	}
	switch {
	case e.Reason == telescopev1.ErrorReason_ETAG_MISMATCH, e.Reason == telescopev1.ErrorReason_REVISION_MISMATCH:
		return summary, "The object changed in Telescope after the plan was made. Run terraform plan again to see the change, then apply."
	case e.Reason == telescopev1.ErrorReason_ALREADY_EXISTS, e.Code == codes.AlreadyExists:
		return summary, "It already exists in Telescope. Import it with terraform import, or remove it from the configuration. The provider never takes over an object that it did not create."
	case e.Reason == telescopev1.ErrorReason_MANAGED_ELSEWHERE:
		return summary, fmt.Sprintf("Another tool manages the object: its label is %q. Change it there, or remove the label from the object first.", e.Metadata["manager"])
	case e.Reason == telescopev1.ErrorReason_LOSES_ACCESS:
		return summary, "The change would take from the provider's own token the right to manage this access. Telescope refused it, and nothing changed. " + e.Message
	case e.Reason == telescopev1.ErrorReason_OIDC_MANAGED_GROUP:
		return summary, "The group is in the group_mapping of an OIDC provider in the server config. The people who sign in through that provider get or lose the membership at sign-in, so it cannot be changed here, and neither can the whole list. telescope_group_member can still add service accounts and people who sign in another way."
	}
	switch e.Code {
	case codes.Unauthenticated:
		return summary, "Telescope refused the token: it is wrong, expired or revoked. Check token or TELESCOPE_TOKEN."
	case codes.PermissionDenied:
		return summary, "The token of the provider has no right to do this. " + e.Message
	case codes.NotFound:
		return summary, "It does not exist in Telescope, or the token of the provider has no right to read it."
	case codes.Aborted:
		return summary, "The object changed in Telescope while the provider worked with it. Run terraform plan again. " + e.Message
	case codes.InvalidArgument:
		return summary, "Telescope refused the values. " + fields(e)
	case codes.FailedPrecondition:
		return summary, "Telescope refused the change in the present state of the object. " + e.Message
	case codes.ResourceExhausted:
		return summary, "A limit of Telescope refused the call. If it is the limit of API calls, apply again later, use a lower -parallelism, or raise api_rate_per_user for the identity of the provider. " + e.Message
	case codes.Unavailable, codes.DeadlineExceeded:
		return summary, "Telescope did not answer. Check that the server can be reached, and try again. " + e.Message
	}
	return summary, e.Error()
}

func fields(e *client.Error) string {
	if len(e.Fields) == 0 {
		return e.Message
	}
	paths := make([]string, 0, len(e.Fields))
	for p := range e.Fields {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var b strings.Builder
	for i, p := range paths {
		if i > 0 {
			b.WriteString("; ")
		}
		b.WriteString(p)
		b.WriteString(": ")
		b.WriteString(e.Fields[p])
	}
	return b.String()
}

func Collect[T any](seq iter.Seq2[T, error]) ([]T, error) {
	var out []T
	for v, err := range seq {
		if err != nil {
			return nil, fmt.Errorf("the list was read only in part: %w", err)
		}
		out = append(out, v)
	}
	return out, nil
}
