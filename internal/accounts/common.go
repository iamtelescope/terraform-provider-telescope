package accounts

import (
	"crypto/rand"
	"math/big"
	"regexp"
	"sort"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	suffixLen      = 6
	suffixAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
)

var slugPrefixPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,55}$`)

func randomSuffix() (string, error) {
	out := make([]byte, suffixLen)
	for i := range out {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(suffixAlphabet))))
		if err != nil {
			return "", err
		}
		out[i] = suffixAlphabet[n.Int64()]
	}
	return string(out), nil
}

func slugFromPrefix(prefix string) (string, error) {
	suffix, err := randomSuffix()
	if err != nil {
		return "", err
	}
	if prefix[len(prefix)-1] == '-' {
		return prefix + suffix, nil
	}
	return prefix + "-" + suffix, nil
}

func sortPermissions(p []tokenPermissionData) {
	sort.SliceStable(p, func(i, j int) bool {
		if p[i].Kind.ValueString() != p[j].Kind.ValueString() {
			return p[i].Kind.ValueString() < p[j].Kind.ValueString()
		}
		return p[i].Name.ValueString() < p[j].Name.ValueString()
	})
}

func timeID(t *timestamppb.Timestamp) string {
	if t == nil {
		return ""
	}
	return t.AsTime().UTC().Format(time.RFC3339Nano)
}
