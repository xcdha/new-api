package model

import (
	"testing"
)

func validBlueprintForTest() *RouteBlueprintConfig {
	return &RouteBlueprintConfig{
		Version: 1,
		Nodes: []RouteBlueprintNode{
			{ID: "start", Type: RouteNodeTypeGroupRequest},
			{ID: "stream", Type: RouteNodeTypeStreamDecision},
			{ID: "primary", Type: RouteNodeTypeChannelCall, ChannelID: 1},
			{ID: "failure", Type: RouteNodeTypeFailureDecision, FailureTypes: []string{RouteFailureTimeout}},
			{ID: "return", Type: RouteNodeTypeReturnResult},
		},
		Edges: []RouteBlueprintEdge{
			{From: "start", To: "stream", FromOutput: RouteOutputDefault},
			{From: "stream", To: "primary", FromOutput: RouteOutputStream},
			{From: "stream", To: "primary", FromOutput: RouteOutputNonStream},
			{From: "primary", To: "return", FromOutput: RouteOutputSuccess},
			{From: "primary", To: "failure", FromOutput: RouteOutputFailure},
			{From: "failure", To: "primary", FromOutput: RouteOutputMatch},
			{From: "failure", To: "return", FromOutput: RouteOutputOtherwise},
		},
	}
}

func TestValidateRouteBlueprintConfigValid(t *testing.T) {
	res := ValidateRouteBlueprintConfig(validBlueprintForTest())
	if !res.Valid {
		t.Fatalf("expected valid blueprint, got errors: %v", res.Errors)
	}
}

func TestValidateRouteBlueprintConfigRejectsMissingOutput(t *testing.T) {
	cfg := validBlueprintForTest()
	cfg.Edges = cfg.Edges[:len(cfg.Edges)-1] // remove failure_decision otherwise edge
	res := ValidateRouteBlueprintConfig(cfg)
	if res.Valid {
		t.Fatal("expected invalid blueprint for missing otherwise output")
	}
}

func TestValidateRouteBlueprintConfigRejectsReturnWithoutChannel(t *testing.T) {
	cfg := &RouteBlueprintConfig{
		Version: 1,
		Nodes: []RouteBlueprintNode{
			{ID: "start", Type: RouteNodeTypeGroupRequest},
			{ID: "ret", Type: RouteNodeTypeReturnResult},
		},
		Edges: []RouteBlueprintEdge{{From: "start", To: "ret", FromOutput: RouteOutputDefault}},
	}
	res := ValidateRouteBlueprintConfig(cfg)
	if res.Valid {
		t.Fatal("expected invalid blueprint for return without channel call")
	}
}

func TestMatchWorkflowCondition(t *testing.T) {
	rc := WorkflowRuleContext{
		Model: "gpt-6.3-astra", Stream: true, UserGroup: "vip", TokenGroup: "GPT-鸡蛋",
		Body: map[string]any{"max_tokens": float64(1024), "metadata": map[string]any{"tier": "fast"}},
	}
	cases := []struct {
		field, op, value string
		want             bool
	}{
		{"model", "eq", "gpt-6.3-astra", true},
		{"model", "starts_with", "gpt-6", true},
		{"stream", "eq", "true", true},
		{"stream", "eq", "false", false},
		{"body.max_tokens", "gte", "1024", true},
		{"body.max_tokens", "lt", "1024", false},
		{"body.metadata.tier", "eq", "fast", true},
		{"user_group", "in", "default,vip", true},
		{"token_group", "ne", "GPT-鸡蛋", false},
	}
	for _, tc := range cases {
		if got := MatchWorkflowCondition(tc.field, tc.op, tc.value, rc); got != tc.want {
			t.Errorf("MatchWorkflowCondition(%q,%q,%q)=%v want %v", tc.field, tc.op, tc.value, got, tc.want)
		}
	}
}

func TestResolveChannelWorkflowRatio(t *testing.T) {
	settingsJSON := `{"billing_multiplier":0.02,"billing_multiplier_rules":[{"field":"model","operator":"eq","value":"special","multiplier":0.005}]}`
	ch := &Channel{OtherSettings: settingsJSON}
	override := 0.01
	rc := WorkflowRuleContext{Model: "gpt-6.3-astra"}
	if got := ResolveChannelWorkflowRatio(ch, 0.009, &override, rc); got != 0.01 {
		t.Fatalf("node override = %v, want 0.01", got)
	}
	rc.Model = "special"
	if got := ResolveChannelWorkflowRatio(ch, 0.009, nil, rc); got != 0.005 {
		t.Fatalf("rule match = %v, want 0.005", got)
	}
	rc.Model = "gpt-6.3-astra"
	if got := ResolveChannelWorkflowRatio(ch, 0.009, nil, rc); got != 0.02 {
		t.Fatalf("channel multiplier = %v, want 0.02", got)
	}
	empty := &Channel{}
	if got := ResolveChannelWorkflowRatio(empty, 0.009, nil, rc); got != 0.009 {
		t.Fatalf("group fallback = %v, want 0.009", got)
	}
}
