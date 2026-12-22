package shared

import (
	"context"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework/diag"
)

const (
	KeyEtag     = "etag"
	KeyUID      = "uid"
	KeyRevision = "revision"
)

type PrivateReader interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
}

type PrivateWriter interface {
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

func GetPrivate(ctx context.Context, p PrivateReader, key string, diags *diag.Diagnostics) string {
	if p == nil {
		return ""
	}
	raw, d := p.GetKey(ctx, key)
	diags.Append(d...)
	if len(raw) == 0 {
		return ""
	}
	var v string
	if err := json.Unmarshal(raw, &v); err != nil {
		diags.AddError("Wrong private state", "The private state key "+key+" is not a string: "+err.Error())
		return ""
	}
	return v
}

func SetPrivate(ctx context.Context, p PrivateWriter, key, value string, diags *diag.Diagnostics) {
	if p == nil {
		return
	}
	raw, err := json.Marshal(value)
	if err != nil {
		diags.AddError("Wrong private state", err.Error())
		return
	}
	diags.Append(p.SetKey(ctx, key, raw)...)
}

func Remember(ctx context.Context, p PrivateWriter, etag, uid string, diags *diag.Diagnostics) {
	SetPrivate(ctx, p, KeyEtag, etag, diags)
	SetPrivate(ctx, p, KeyUID, uid, diags)
}

func SameObject(ctx context.Context, p PrivateReader, what, uid string, diags *diag.Diagnostics) bool {
	stored := GetPrivate(ctx, p, KeyUID, diags)
	if stored == "" || uid == "" || stored == uid {
		return true
	}
	diags.AddError(what+" was replaced",
		"The object in Telescope with this address is another one: it was deleted and made again outside Terraform. "+
			"Import it again with terraform import, or remove it from the state with terraform state rm. Terraform does not take it over on its own.")
	return false
}
