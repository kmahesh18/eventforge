package workflows

import (
	"encoding/json"
	"testing"
)

func TestValidateDAGAndCycleDetection(t *testing.T) {
	valid := Definition{
		Nodes: []NodeDef{
			{Key: "in", Type: "input.artifact"},
			{Key: "resize", Type: "image.resize"},
			{Key: "thumb", Type: "image.thumbnail"},
			{Key: "join", Type: "control.join"},
			{Key: "zip", Type: "archive.zip"},
		},
		Edges: []EdgeDef{
			{Source: "in", Target: "resize"},
			{Source: "in", Target: "thumb"},
			{Source: "resize", Target: "join"},
			{Source: "thumb", Target: "join"},
			{Source: "join", Target: "zip"},
		},
	}
	order, err := ValidateDAG(valid)
	if err != nil {
		t.Fatalf("expected valid fan-out/fan-in DAG, got error: %v", err)
	}
	if len(order) != 5 || order[0] != "in" || order[4] != "zip" {
		t.Fatalf("unexpected topological order: %v", order)
	}

	cyclic := Definition{
		Nodes: []NodeDef{
			{Key: "a", Type: "image.resize"},
			{Key: "b", Type: "image.compress"},
		},
		Edges: []EdgeDef{
			{Source: "a", Target: "b"},
			{Source: "b", Target: "a"},
		},
	}
	if _, err := ValidateDAG(cyclic); err == nil {
		t.Fatal("expected cycle to be rejected")
	}
}

func TestConstrainedConditionEvaluator(t *testing.T) {
	upstream := map[string]any{
		"output_size_bytes": float64(42000),
		"format":            "png",
		"nested":            map[string]any{"ok": true},
	}
	if !EvaluateCondition(json.RawMessage(`{"field":"output_size_bytes","operator":">","value":"10000"}`), upstream) {
		t.Fatal("expected 42000 > 10000 to be true")
	}
	if EvaluateCondition(json.RawMessage(`{"field":"format","operator":"==","value":"jpeg"}`), upstream) {
		t.Fatal("expected png == jpeg to be false")
	}
	if !EvaluateCondition(json.RawMessage(`{"field":"nested.ok","operator":"exists","value":""}`), upstream) {
		t.Fatal("expected nested.ok exists to be true")
	}
}
