package shared

import (
	"fmt"
	"sort"
	"strings"
)

const IDSeparator = "/"

func JoinID(parts ...string) string {
	return strings.Join(parts, IDSeparator)
}

func SplitID(id string, names ...string) ([]string, error) {
	parts := strings.Split(id, IDSeparator)
	if len(parts) != len(names) {
		return nil, fmt.Errorf("the import ID %q must have the form %s", id, "<"+strings.Join(names, ">"+IDSeparator+"<")+">")
	}
	for i, p := range parts {
		if p == "" {
			return nil, fmt.Errorf("the import ID %q has an empty %s", id, names[i])
		}
	}
	return parts, nil
}

func SplitIDTail(id string, names ...string) ([]string, error) {
	parts := strings.SplitN(id, IDSeparator, len(names))
	if len(parts) != len(names) {
		return SplitID(id, names...)
	}
	for i, p := range parts {
		if p == "" {
			return nil, fmt.Errorf("the import ID %q has an empty %s", id, names[i])
		}
	}
	return parts, nil
}

func sortStrings(s []string) {
	sort.Strings(s)
}
