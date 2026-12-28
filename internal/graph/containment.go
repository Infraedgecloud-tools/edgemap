package graph

import (
	"slices"
	"strings"
	"unicode"

	"github.com/Infraedgecloud-tools/edgemap/internal/catalog"
)

func (b *builder) group(id, label, kind, parent string) {
	if b.graph.Nodes[id] == nil {
		b.graph.Nodes[id] = &Node{ID: id, Label: label, Type: kind, Container: parent, Group: true}
	}
}

func (b *builder) containment() {
	original := b.graph.IDs()
	for _, id := range original {
		n := b.graph.Nodes[id]
		if !strings.HasPrefix(n.Type, "aws_") && (n.Type != "module" || n.Region == "") {
			continue
		}
		region := "region:" + n.Region
		b.group(region, n.Region, "region", "")
		n.Container = region
		if metadata, _ := catalog.Lookup(n.Type); metadata.Global {
			b.group("global", "Global", "global", "")
			n.Container = "global"
		}
		if holdsNetwork(n.Type) {
			n.Group = true
			for _, tier := range []string{"public", "private", "subnets"} {
				b.group(id+".tier."+tier, tier, "tier", id)
			}
		}
	}
	// Establish subnet tiers before placing resources that refer to them.
	public := b.internetSubnets()
	for _, id := range original {
		n := b.graph.Nodes[id]
		if n.Type == "aws_default_subnet" {
			if vpc := b.defaultVPC(n); vpc != "" && !n.Disabled {
				n.Container = vpc + ".tier." + b.defaultTier(n, vpc, public)
			}
			continue
		}
		if n.Type != "aws_subnet" {
			continue
		}
		parents := b.references(n, "vpc_id")
		slices.Sort(parents)
		parents = slices.Compact(parents)
		if n.Disabled {
			continue
		}
		if len(parents) != 1 {
			// "try(association.vpc_id, vpc.id)" names helpers beside the VPC itself.
			parents = slices.DeleteFunc(parents, func(p string) bool { return b.graph.Nodes[p] == nil || !b.graph.Nodes[p].Group })
		}
		if len(parents) != 1 {
			b.graph.Warnings = append(b.graph.Warnings, id+": unresolved VPC")
			continue
		}
		parent := b.graph.Nodes[parents[0]]
		if parent == nil || !parent.Group {
			continue
		}
		n.Container = parent.ID + ".tier." + b.tier(n, public)
	}
	// A fixed point handles subnet-group and cluster indirection, without relying
	// on dependency edges as the source of containment.
	for pass := 0; pass < len(original); pass++ {
		changed := false
		for _, id := range original {
			n := b.graph.Nodes[id]
			if catalog.IsSubnet(n.Type) || n.Group {
				continue
			}
			metadata, _ := catalog.Lookup(n.Type)
			if metadata.Global || n.Region == "" {
				continue
			}
			var containers []string
			if len(metadata.ParentAttributes) > 0 {
				containers = b.networks(n, metadata.ParentAttributes)
			}
			for _, attributes := range catalog.Networks {
				if len(containers) == 0 {
					containers = b.networks(n, attributes)
				}
			}
			if len(containers) == 0 {
				continue
			}
			parent := b.commonContainer(containers)
			if parent != "" && parent != n.Container {
				n.Container = parent
				changed = true
			}
		}
		if !changed {
			break
		}
	}
}

// networks returns the tiers and VPCs that the named attributes lead to.
func (b *builder) networks(n *Node, attributes []string) []string {
	var containers []string
	for _, parent := range b.references(n, attributes...) {
		target := b.graph.Nodes[parent]
		if target == nil {
			continue
		}
		candidate := target.Container
		if holdsNetwork(target.Type) || target.Type == "tier" {
			candidate = target.ID
		}
		// Only resolved network placement is useful evidence.
		c := b.graph.Nodes[candidate]
		if c != nil && (c.Type == "tier" || holdsNetwork(c.Type)) {
			containers = append(containers, candidate)
		}
	}
	return containers
}

// holdsNetwork reports whether a node type is drawn as a network with tiers.
func holdsNetwork(kind string) bool { return catalog.IsVPC(kind) || kind == "aws_vpc_module" }

// defaultVPC finds the VPC of a default subnet. The subnet names only its
// availability zone, but a region has one default VPC, so one that is declared
// beside it for the same provider is its own.
func (b *builder) defaultVPC(subnet *Node) string {
	found := ""
	for _, id := range b.graph.IDs() {
		n := b.graph.Nodes[id]
		isDefault := n.Type == "aws_default_vpc" || n.Type == "aws_vpc" && n.Data && n.Attributes["default"].Value == true
		if !isDefault || n.Disabled || !beside(n, subnet) {
			continue
		}
		if found != "" {
			return ""
		}
		found = id
	}
	return found
}

func beside(a, b *Node) bool {
	return a.Scope == b.Scope && a.Region == b.Region &&
		slices.Equal(a.Attributes["provider"].References, b.Attributes["provider"].References)
}

// defaultTier is public unless the files say otherwise: AWS routes default
// subnets to the internet, until something manages their route table.
func (b *builder) defaultTier(subnet *Node, vpc string, public map[string]bool) string {
	tier := b.tier(subnet, public)
	if tier != "subnets" || subnet.Attributes["map_public_ip_on_launch"].Value == false {
		return tier
	}
	for _, id := range b.graph.IDs() {
		n := b.graph.Nodes[id]
		if n.Type == "aws_default_route_table" && !n.Disabled && !b.internetRoute(n) &&
			slices.Contains(b.references(n, "default_route_table_id"), vpc) {
			return tier
		}
	}
	return "public"
}

func (b *builder) prune() {
	// Empty tiers/regions add noise and would suggest nonexistent infrastructure.
	for pass := 0; pass < 3; pass++ {
		used := map[string]bool{}
		for _, edge := range b.graph.Edges {
			used[edge.From] = true
			used[edge.To] = true
		}
		for _, n := range b.graph.Nodes {
			used[n.Container] = true
		}
		for id, n := range b.graph.Nodes {
			if n.Group && !used[id] && Synthetic(n.Type) {
				delete(b.graph.Nodes, id)
			}
		}
	}
}

func (b *builder) commonContainer(ids []string) string {
	candidate := ids[0]
	for candidate != "" {
		all := true
		for _, id := range ids[1:] {
			if id != candidate && !b.graph.Ancestor(id, candidate) {
				all = false
				break
			}
		}
		if all {
			return candidate
		}
		n := b.graph.Nodes[candidate]
		if n == nil {
			return ""
		}
		candidate = n.Container
	}
	return ""
}

// internetSubnets indexes subnets associated with a route table that has a
// default route to an internet gateway, inline or as a separate aws_route.
func (b *builder) internetSubnets() map[string]bool {
	internetTables := map[string]bool{}
	for _, id := range b.graph.IDs() {
		n := b.graph.Nodes[id]
		switch {
		case n.Disabled:
		case n.Type == "aws_route_table" && b.internetRoute(n):
			internetTables[id] = true
		case n.Type == "aws_route" && b.internetRoute(n):
			for _, table := range b.references(n, "route_table_id") {
				internetTables[table] = true
			}
		}
	}
	subnets := map[string]bool{}
	for _, id := range b.graph.IDs() {
		n := b.graph.Nodes[id]
		if n.Type != "aws_route_table_association" || n.Disabled {
			continue
		}
		for _, table := range b.references(n, "route_table_id") {
			if internetTables[table] {
				for _, subnet := range b.references(n, "subnet_id") {
					subnets[subnet] = true
				}
			}
		}
	}
	return subnets
}

func (b *builder) tier(n *Node, internetSubnets map[string]bool) string {
	if n.Attributes["map_public_ip_on_launch"].Value == true {
		return "public"
	}
	// An IGW default route is stronger evidence than a private Name tag.
	if internetSubnets[n.ID] {
		return "public"
	}
	// A Name tag is what the author called the subnet in AWS, the resource name
	// what they called it in the files. The tag wins when it says anything.
	tags, _ := n.Attributes["tags"].Value.(map[string]any)
	name, _ := tags["Name"].(string)
	for _, name := range []string{name, n.Label} {
		words := map[string]bool{}
		for _, word := range strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}) {
			words[word] = true
		}
		// A name that mentions both is ambiguous, not evidence for either tier.
		switch {
		case words["public"] && !words["private"]:
			return "public"
		case words["private"] && !words["public"]:
			return "private"
		}
	}
	return "subnets"
}

func (b *builder) internetRoute(n *Node) bool {
	for key, attr := range n.Attributes {
		if key != "gateway_id" && !strings.HasSuffix(key, ".gateway_id") {
			continue
		}
		prefix := strings.TrimSuffix(key, "gateway_id")
		cidr := textAttr(n.Attributes, prefix+"cidr_block")
		if cidr == "" {
			cidr = textAttr(n.Attributes, prefix+"destination_cidr_block")
		}
		ipv6 := textAttr(n.Attributes, prefix+"ipv6_cidr_block")
		if ipv6 == "" {
			ipv6 = textAttr(n.Attributes, prefix+"destination_ipv6_cidr_block")
		}
		if cidr != "0.0.0.0/0" && ipv6 != "::/0" {
			continue
		}
		for _, ref := range attr.References {
			for _, id := range b.resolve(n.Scope+ref, map[string]bool{}) {
				if target := b.graph.Nodes[id]; target != nil && target.Type == "aws_internet_gateway" {
					return true
				}
			}
		}
	}
	return false
}
