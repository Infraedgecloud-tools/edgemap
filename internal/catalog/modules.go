package catalog

import "strings"

// helpers are published AWS modules that create nothing by themselves.
var helpers = map[string]bool{"label": true, "ecs-container-definition": true}

// HelperModule reports whether a published module only works out values, such as
// names, tags and address ranges, and so creates no infrastructure.
func HelperModule(source string) bool {
	source, _, _ = strings.Cut(source, "?")
	parts := strings.Split(source, "/")
	for i, part := range parts {
		part = strings.TrimSuffix(part, ".git")
		if part == "terraform-null-label" || strings.HasPrefix(part, "terraform-cidr-") {
			return true
		}
		if name, ok := strings.CutPrefix(part, "terraform-aws-"); ok && helpers[name] {
			return true
		}
		// A registry address is namespace/name/provider, perhaps behind a hostname.
		if i < 2 || strings.HasPrefix(source, ".") || strings.Contains(source, ":") {
			continue
		}
		switch {
		case part == "null" && parts[i-1] == "label", part == "cidr", part == "aws" && helpers[parts[i-1]]:
			return true
		}
	}
	return false
}
