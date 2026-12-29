package catalog

import "testing"

func TestHelperModule(t *testing.T) {
	for source, want := range map[string]bool{
		"cloudposse/label/null":                                                true,
		"registry.terraform.io/cloudposse/label/null":                          true,
		"aws-ia/label/aws":                                                     true,
		"drewmullen/subnets/cidr":                                              true,
		"cloudposse/ecs-container-definition/aws":                              true,
		"git::https://github.com/cloudposse/terraform-null-label.git?ref=0.25": true,
		"cloudposse/vpc/aws":                                                   false,
		"terraform-aws-modules/lambda/aws":                                     false,
		"./modules/label/null":                                                 false,
		"../cidr":                                                              false,
		"":                                                                     false,
	} {
		if got := HelperModule(source); got != want {
			t.Errorf("HelperModule(%q) = %v, want %v", source, got, want)
		}
	}
}
