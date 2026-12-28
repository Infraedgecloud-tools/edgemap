package catalog

import (
	"strings"
	"testing"
)

func TestIconPrefersTheLongestPrefix(t *testing.T) {
	for kind, want := range map[string]string{
		"aws_lambda_function":              iconLambda,
		"aws_lambda_event_source_mapping":  iconLambda,
		"aws_cloudwatch_event_target":      iconEvents,
		"aws_cloudwatch_log_stream":        iconWatch,
		"aws_route53_health_check":         iconDNS,
		"aws_route":                        iconRoutes,
		"aws_vpc_security_group_vpc_thing": iconFirewall,
		"aws_iam_role_policy_attachment":   iconPolicy,
		"aws_iam_role":                     iconRole,
		"aws_iam_user":                     iconIAM,
		"aws_subnet":                       "",
		"google_storage_bucket":            "",
		"aws_":                             "",
		"":                                 "",
	} {
		if got := Icon(kind); got != want {
			t.Errorf("Icon(%q) = %q, want %q", kind, got, want)
		}
	}
}

func TestModuleIcon(t *testing.T) {
	for source, want := range map[string]string{
		"terraform-aws-modules/ecs/aws":                                                       iconECS,
		"terraform-aws-modules/ecs/aws//modules/service @ 5.0":                                iconECS,
		"registry.terraform.io/terraform-aws-modules/sqs/aws":                                 iconSQS,
		"git::https://github.com/terraform-aws-modules/terraform-aws-s3-bucket.git?ref=v4":    iconS3,
		"git@github.com:terraform-aws-modules/terraform-aws-iam.git//modules/iam-role?ref=v5": iconIAM,
		"terraform-aws-modules/unheard-of/aws":                                                "",
		"./modules/lambda":                                                                    "",
		"../lambda/aws":                                                                       "",
		"":                                                                                    "",
	} {
		if got := ModuleIcon(source); got != want {
			t.Errorf("ModuleIcon(%q) = %q, want %q", source, got, want)
		}
	}
}

// A path that is not encoded, or is absolute, would not name a file on the host.
func TestIconPathsAreWellFormed(t *testing.T) {
	check := func(name, icon string) {
		if icon != "" && (strings.ContainsAny(icon, " ?#\\") || strings.HasPrefix(icon, "/") || !strings.HasSuffix(icon, ".svg")) {
			t.Errorf("%s: malformed icon path %q", name, icon)
		}
	}
	for kind, resource := range AWS {
		check(kind, resource.Icon)
	}
	for _, table := range []map[string]string{families, modules, containers} {
		for name, icon := range table {
			if icon == "" {
				t.Errorf("%s: empty icon", name)
			}
			check(name, icon)
		}
	}
}
