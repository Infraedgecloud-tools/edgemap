package graph

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Infraedgecloud-tools/edgemap/internal/parse"
)

func TestDefaultSubnetPlacement(t *testing.T) {
	const (
		vpc    = "resource \"aws_default_vpc\" \"this\" {}\n"
		subnet = "resource \"aws_default_subnet\" \"a\" { availability_zone = \"eu-west-2a\" }\n"
		region = "provider \"aws\" { region = \"eu-west-2\" }\n"
	)
	for name, tc := range map[string]struct{ config, want string }{
		"public by default": {vpc + subnet, "aws_default_vpc.this.tier.public"},
		"looked up": {`data "aws_vpc" "main" { default = true }
` + subnet, "data.aws_vpc.main.tier.public"},
		"no public addresses": {vpc + `resource "aws_default_subnet" "a" {
  availability_zone       = "eu-west-2a"
  map_public_ip_on_launch = false
}`, "aws_default_vpc.this.tier.subnets"},
		"managed routes lead nowhere": {vpc + subnet + `resource "aws_default_route_table" "main" {
  default_route_table_id = aws_default_vpc.this.default_route_table_id
}`, "aws_default_vpc.this.tier.subnets"},
		"an ordinary VPC is not the default one": {`resource "aws_vpc" "app" {}
` + subnet, "region:eu-west-2"},
		"another account": {`provider "aws" {
  alias  = "other"
  region = "eu-west-2"
}
resource "aws_default_vpc" "this" { provider = aws.other }
` + subnet, "region:eu-west-2"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(region+tc.config), 0o600); err != nil {
				t.Fatal(err)
			}
			g, err := Build(context.Background(), parse.Terraform{}, dir)
			if err != nil {
				t.Fatal(err)
			}
			if got := g.Nodes["aws_default_subnet.a"].Container; got != tc.want {
				t.Errorf("subnet is in %q, want %q", got, tc.want)
			}
		})
	}
}
