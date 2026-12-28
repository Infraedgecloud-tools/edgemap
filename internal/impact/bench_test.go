package impact

import (
	"fmt"
	"testing"

	"github.com/Infraedgecloud-tools/edgemap/internal/graph"
)

// chain is a graph in which every resource refers to the one before it.
func chain(length int) (*graph.Graph, []string) {
	g := &graph.Graph{Nodes: map[string]*graph.Node{}}
	var ids []string
	for i := range length {
		id := fmt.Sprintf("aws_instance.n%05d", i)
		g.Nodes[id] = &graph.Node{ID: id, Type: "aws_instance", Label: id}
		if i > 0 {
			g.Edges = append(g.Edges, graph.Edge{From: id, To: ids[i-1]})
		}
		ids = append(ids, id)
	}
	return g, ids
}

// Every resource in a long chain changes: the most that a report has to trace.
func BenchmarkLongChain(b *testing.B) {
	for _, length := range []int{100, 1000} {
		b.Run(fmt.Sprint(length), func(b *testing.B) {
			g, ids := chain(length)
			for b.Loop() {
				if _, err := WhatIf(g, ids); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
