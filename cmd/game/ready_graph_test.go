package main

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"
)

// The compact graph retains the same direct containment edges as full
// histories, including diamonds and unrelated intermediate commits.
func TestReadyCompactAncestryKeepsEveryContainmentEdge(t *testing.T) {
	random := rand.New(rand.NewSource(19))
	for example := 0; example < 40; example++ {
		graph := make(map[string][]string)
		var ids []string
		for i := 0; i < 40; i++ {
			id := fmt.Sprintf("commit-%02d", i)
			graph[id] = nil
			if i%3 == 0 {
				ids = append(ids, id)
			}
			for parent := 0; parent < i; parent++ {
				if random.Intn(12) == 0 {
					graph[id] = append(graph[id], fmt.Sprintf("commit-%02d", parent))
				}
			}
		}
		base := "commit-39"
		full := make(map[string]map[string]bool)
		for _, id := range append(append([]string(nil), ids...), base) {
			full[id] = readyReachable(id, graph)
		}
		compact := readyAncestors(ids, base, graph)
		fullEdges, _ := readyEdges(append([]string(nil), ids...), full)
		compactEdges, _ := readyEdges(append([]string(nil), ids...), compact)
		if !reflect.DeepEqual(edgeSet(fullEdges), edgeSet(compactEdges)) {
			t.Fatalf("example %d lost a direct edge", example)
		}
	}
}

func edgeSet(edges map[string][]string) map[string]bool {
	result := map[string]bool{}
	for parent, children := range edges {
		for _, child := range children {
			result[parent+" -> "+child] = true
		}
	}
	return result
}
