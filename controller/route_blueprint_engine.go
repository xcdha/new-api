package controller

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relay/requestplugin"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

func isWorkflowTextRequest(c *gin.Context, relayInfo *relaycommon.RelayInfo, relayFormat types.RelayFormat) bool {
	if relayInfo == nil || c == nil || c.Request == nil {
		return false
	}
	if relayFormat == types.RelayFormatOpenAIRealtime {
		return false
	}
	path := strings.ToLower(c.Request.URL.Path)
	if strings.Contains(path, "/images/") || strings.Contains(path, "/audio/") ||
		strings.Contains(path, "/embeddings") || strings.Contains(path, "/rerank") {
		return false
	}
	return strings.Contains(path, "/chat/completions") || strings.HasSuffix(path, "/responses") ||
		strings.HasSuffix(path, "/responses/compact") || strings.HasSuffix(path, "/messages") ||
		strings.Contains(path, ":generatecontent") || strings.HasSuffix(path, "/completions")
}

func routeBlueprintEdgeNext(lookup map[string]map[string][]model.RouteBlueprintEdge, nodeID, output string) (model.RouteBlueprintEdge, bool) {
	outs := lookup[nodeID]
	if outs == nil {
		return model.RouteBlueprintEdge{}, false
	}
	edges := outs[output]
	if len(edges) == 0 {
		return model.RouteBlueprintEdge{}, false
	}
	return edges[0], true
}

func routeBlueprintWeightedNext(lookup map[string]map[string][]model.RouteBlueprintEdge, nodeID string) (model.RouteBlueprintEdge, bool) {
	outs := lookup[nodeID]
	if outs == nil {
		return model.RouteBlueprintEdge{}, false
	}
	edges := make([]model.RouteBlueprintEdge, 0)
	for _, list := range outs {
		edges = append(edges, list...)
	}
	if len(edges) == 0 {
		return model.RouteBlueprintEdge{}, false
	}
	if len(edges) == 1 {
		return edges[0], true
	}
	total := 0.0
	for _, edge := range edges {
		w := edge.Weight
		if w <= 0 {
			w = 1
		}
		total += w
	}
	if total <= 0 {
		return edges[0], true
	}
	pick := rand.Float64() * total
	acc := 0.0
	for _, edge := range edges {
		w := edge.Weight
		if w <= 0 {
			w = 1
		}
		acc += w
		if pick <= acc {
			return edge, true
		}
	}
	return edges[len(edges)-1], true
}

func routeBlueprintInfof(format string, args ...any) {
	_ = format
	_ = args
}

func buildWorkflowRuleContext(c *gin.Context, relayInfo *relaycommon.RelayInfo) model.WorkflowRuleContext {
	rc := model.WorkflowRuleContext{
		Model:       relayInfo.OriginModelName,
		Stream:      relayInfo.IsStream,
		UserGroup:   relayInfo.UserGroup,
		TokenGroup:  relayInfo.TokenGroup,
		RequestPath: "",
	}
	if c != nil {
		rc.Header = c.Request.Header
		if c.Request != nil && c.Request.URL != nil {
			rc.RequestPath = c.Request.URL.Path
		}
		if storage, err := common.GetBodyStorage(c); err == nil {
			if data, err := storage.Bytes(); err == nil && len(data) > 0 {
				var body map[string]any
				if json.Unmarshal(data, &body) == nil {
					rc.Body = body
				}
			}
		}
	}
	return rc
}

func mergeOpenAIMessages(messages *[]dto.Message, prompt string) {
	if messages == nil {
		return
	}
	if len(*messages) > 0 && strings.EqualFold((*messages)[0].Role, "system") {
		if content, ok := (*messages)[0].Content.(string); ok {
			(*messages)[0].Content = prompt + "\n" + content
			return
		}
	}
	*messages = append([]dto.Message{{Role: "system", Content: prompt}}, (*messages)...)
}

func mergeClaudeSystem(system *any, prompt string) {
	if system == nil {
		*system = prompt
		return
	}
	switch v := (*system).(type) {
	case string:
		*system = prompt + "\n" + v
	case []any:
		*system = append([]any{map[string]any{"type": "text", "text": prompt}}, v...)
	default:
		*system = prompt
	}
}

func mergeResponsesInstructions(instructions *json.RawMessage, prompt string) {
	if instructions == nil || len(*instructions) == 0 || string(*instructions) == "null" {
		b, _ := json.Marshal(prompt)
		*instructions = b
		return
	}
	var existing string
	if json.Unmarshal(*instructions, &existing) == nil {
		b, _ := json.Marshal(prompt + "\n" + existing)
		*instructions = b
		return
	}
	b, _ := json.Marshal(prompt)
	*instructions = b
}

func applyPromptToBodyMap(path string, body map[string]any, prompt string) {
	lower := strings.ToLower(path)
	mergeMessages := func() {
		raw, ok := body["messages"].([]any)
		if !ok {
			body["messages"] = []any{map[string]any{"role": "system", "content": prompt}}
			return
		}
		if len(raw) > 0 {
			if first, ok := raw[0].(map[string]any); ok && strings.EqualFold(fmt.Sprint(first["role"]), "system") {
				if content, ok := first["content"].(string); ok {
					first["content"] = prompt + "\n" + content
					return
				}
			}
		}
		body["messages"] = append([]any{map[string]any{"role": "system", "content": prompt}}, raw...)
	}
	if strings.Contains(lower, "/messages") {
		switch v := body["system"].(type) {
		case string:
			body["system"] = prompt + "\n" + v
		case []any:
			body["system"] = append([]any{map[string]any{"type": "text", "text": prompt}}, v...)
		default:
			body["system"] = prompt
		}
		return
	}
	if strings.Contains(lower, "/responses") {
		if existing, ok := body["instructions"].(string); ok && existing != "" {
			body["instructions"] = prompt + "\n" + existing
		} else {
			body["instructions"] = prompt
		}
		return
	}
	if strings.Contains(lower, ":generatecontent") || strings.Contains(lower, "generatecontent") {
		key := "system_instruction"
		if _, ok := body[key]; !ok {
			if _, ok := body["systemInstruction"]; ok {
				key = "systemInstruction"
			}
		}
		if existing, ok := body[key].(map[string]any); ok {
			parts, _ := existing["parts"].([]any)
			existing["parts"] = append([]any{map[string]any{"text": prompt}}, parts...)
			body[key] = existing
		} else {
			body[key] = map[string]any{"parts": []any{map[string]any{"text": prompt}}}
		}
		return
	}
	mergeMessages()
}

func applyWorkflowPrompt(c *gin.Context, relayInfo *relaycommon.RelayInfo, prompt string) error {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return nil
	}
	switch req := relayInfo.Request.(type) {
	case *dto.GeneralOpenAIRequest:
		mergeOpenAIMessages(&req.Messages, prompt)
	case *dto.ClaudeRequest:
		mergeClaudeSystem(&req.System, prompt)
	case *dto.OpenAIResponsesRequest:
		mergeResponsesInstructions(&req.Instructions, prompt)
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return err
	}
	data, err := storage.Bytes()
	if err != nil {
		return err
	}
	var body map[string]any
	if json.Unmarshal(data, &body) != nil {
		return nil
	}
	applyPromptToBodyMap(c.Request.URL.Path, body, prompt)
	newData, err := json.Marshal(body)
	if err != nil {
		return err
	}
	newStorage, err := common.CreateBodyStorage(newData)
	if err != nil {
		return err
	}
	c.Set(common.KeyBodyStorage, newStorage)
	c.Request.Body = io.NopCloser(bytes.NewReader(newData))
	c.Request.ContentLength = int64(len(newData))
	_ = storage.Close()
	return nil
}

func classifyBlueprintFailure(err *types.NewAPIError) string {
	if err == nil {
		return ""
	}
	status := err.StatusCode
	if status == http.StatusTooManyRequests {
		return model.RouteFailureRateLimited
	}
	lower := strings.ToLower(err.Error())
	if status == http.StatusRequestTimeout || status == http.StatusGatewayTimeout ||
		strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline exceeded") {
		return model.RouteFailureTimeout
	}
	if status >= 500 {
		return model.RouteFailureUpstream
	}
	if err.GetErrorCode() == types.ErrorCodeDoRequestFailed {
		return model.RouteFailureRetryable
	}
	return model.RouteFailureRetryable
}

func failureTypeMatches(failureType string, configured []string) bool {
	if len(configured) == 0 {
		return failureType == model.RouteFailureRetryable ||
			failureType == model.RouteFailureRateLimited ||
			failureType == model.RouteFailureTimeout ||
			failureType == model.RouteFailureUpstream
	}
	for _, item := range configured {
		item = strings.ToLower(strings.TrimSpace(item))
		if item == "all" || item == failureType {
			return true
		}
	}
	return false
}

func executeBlueprintChannelCall(c *gin.Context, relayInfo *relaycommon.RelayInfo, relayFormat types.RelayFormat, node model.RouteBlueprintNode, step int) (*types.NewAPIError, *model.Channel) {
	channel, err := model.GetChannelById(node.ChannelID, true)
	if err != nil || channel == nil {
		return types.NewError(errors.New("route blueprint channel not found"), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry()), nil
	}
	if channel.Status != common.ChannelStatusEnabled {
		return types.NewError(errors.New("route blueprint channel is disabled"), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry()), channel
	}

	relayInfo.StreamStatus = nil
	relayInfo.PerformanceBusinessRejection = false
	relayInfo.PerformanceOutputTokens = 0
	relayInfo.RetryIndex = step
	relayInfo.LastError = nil

	service.RequestPolicy(c).BeginAttempt(channel, relayInfo.UsingGroup)
	if setupErr := middleware.SetupContextForSelectedChannel(c, channel, relayInfo.OriginModelName); setupErr != nil {
		return setupErr, channel
	}
	service.AppendUsedChannel(c, channel.Id)

	baseInfo := helper.HandleGroupRatio(c, relayInfo)
	baseRatio := baseInfo.GroupRatio
	rc := buildWorkflowRuleContext(c, relayInfo)
	effectiveRatio := model.ResolveChannelWorkflowRatio(channel, baseRatio, node.BillingMultiplier, rc)
	relayInfo.PriceData.GroupRatioInfo = baseInfo
	relayInfo.PriceData.GroupRatioInfo.GroupRatio = effectiveRatio
	relayInfo.GroupBaseRatio = &baseRatio
	relayInfo.WorkflowRatio = &effectiveRatio

	if billingErr := service.PrepareTieredBillingForSelectedGroup(c, relayInfo); billingErr != nil {
		return billingErr, channel
	}

	bodyStorage, bodyErr := common.GetBodyStorage(c)
	if bodyErr != nil {
		if common.IsRequestBodyTooLargeError(bodyErr) || errors.Is(bodyErr, common.ErrRequestBodyTooLarge) {
			return types.NewErrorWithStatusCode(bodyErr, types.ErrorCodeReadRequestBodyFailed, http.StatusRequestEntityTooLarge, types.ErrOptionWithSkipRetry()), channel
		}
		return types.NewErrorWithStatusCode(bodyErr, types.ErrorCodeReadRequestBodyFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry()), channel
	}
	c.Request.Body = io.NopCloser(bodyStorage)

	finishReply := requestplugin.Reply(c, relayFormat, relayInfo)
	var relayErr *types.NewAPIError
	switch relayFormat {
	case types.RelayFormatClaude:
		relayErr = relay.ClaudeHelper(c, relayInfo)
	case types.RelayFormatGemini:
		relayErr = geminiRelayHandler(c, relayInfo)
	default:
		relayErr = relayHandler(c, relayInfo)
	}
	finishReply()

	if relayErr == nil {
		service.MarkRequestPolicySuccess(c, relayInfo.StreamStatus)
		relayInfo.LastError = nil
		return nil, channel
	}

	relayErr = service.NormalizeViolationFeeError(relayErr)
	relayInfo.LastError = relayErr
	decision := service.PolicyDecision{Action: "retry", Reason: "route_blueprint_failure", Source: "workflow"}
	service.RecordPolicyFailure(c, channel.Id, relayErr, decision)
	processChannelError(c, *types.NewChannelError(channel.Id, channel.Type, channel.Name, channel.ChannelInfo.IsMultiKey, common.GetContextKeyString(c, constant.ContextKeyChannelKey), channel.GetAutoBan()), relayErr, relayInfo)
	return relayErr, channel
}

func executeRouteBlueprint(c *gin.Context, relayInfo *relaycommon.RelayInfo, relayFormat types.RelayFormat, cfg *model.RouteBlueprintConfig) *types.NewAPIError {
	if cfg == nil {
		return nil
	}
	nodes := make(map[string]*model.RouteBlueprintNode, len(cfg.Nodes))
	lookup := make(map[string]map[string][]model.RouteBlueprintEdge, len(cfg.Nodes))
	var start *model.RouteBlueprintNode
	for i := range cfg.Nodes {
		node := &cfg.Nodes[i]
		nodes[node.ID] = node
		if node.Type == model.RouteNodeTypeGroupRequest && start == nil {
			start = node
		}
	}
	for _, edge := range cfg.Edges {
		if lookup[edge.From] == nil {
			lookup[edge.From] = make(map[string][]model.RouteBlueprintEdge)
		}
		out := edge.FromOutput
		if out == "" {
			out = model.RouteOutputDefault
		}
		lookup[edge.From][out] = append(lookup[edge.From][out], edge)
	}
	if start == nil {
		return types.NewError(errors.New("route blueprint has no group_request node"), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}

	current := start
	var lastErr *types.NewAPIError
	channelSteps := 0
	for step := 0; step < 256; step++ {
		if current == nil {
			if lastErr != nil {
				return lastErr
			}
			return types.NewError(errors.New("route blueprint path ended unexpectedly"), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
		}
		switch current.Type {
		case model.RouteNodeTypeGroupRequest:
			next, ok := routeBlueprintEdgeNext(lookup, current.ID, model.RouteOutputDefault)
			if !ok {
				return types.NewError(errors.New("route blueprint group request output is not connected"), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
			}
			current = nodes[next.To]
		case model.RouteNodeTypeInsertPrompt:
			if err := applyWorkflowPrompt(c, relayInfo, current.Prompt); err != nil {
				return types.NewError(err, types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
			}
			next, ok := routeBlueprintEdgeNext(lookup, current.ID, model.RouteOutputDefault)
			if !ok {
				return types.NewError(errors.New("route blueprint prompt output is not connected"), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
			}
			current = nodes[next.To]
		case model.RouteNodeTypeStreamDecision:
			output := model.RouteOutputNonStream
			if relayInfo.IsStream {
				output = model.RouteOutputStream
			}
			next, ok := routeBlueprintEdgeNext(lookup, current.ID, output)
			if !ok {
				return types.NewError(fmt.Errorf("route blueprint stream decision %s output %s is not connected", current.ID, output), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
			}
			current = nodes[next.To]
		case model.RouteNodeTypeWeightedSplit:
			next, ok := routeBlueprintWeightedNext(lookup, current.ID)
			if !ok {
				return types.NewError(errors.New("route blueprint weighted split has no output"), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
			}
			current = nodes[next.To]
		case model.RouteNodeTypeConditionRouter:
			rc := buildWorkflowRuleContext(c, relayInfo)
			output := model.RouteOutputOtherwise
			for _, branch := range current.Branches {
				if model.MatchWorkflowCondition(branch.Field, branch.Operator, branch.Value, rc) {
					output = branch.Handle
					break
				}
			}
			next, ok := routeBlueprintEdgeNext(lookup, current.ID, output)
			if !ok {
				if output != model.RouteOutputOtherwise {
					next, ok = routeBlueprintEdgeNext(lookup, current.ID, model.RouteOutputOtherwise)
				}
			}
			if !ok {
				return types.NewError(fmt.Errorf("route blueprint condition router %s output %s is not connected", current.ID, output), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
			}
			current = nodes[next.To]
		case model.RouteNodeTypeFailureDecision:
			failureType := classifyBlueprintFailure(lastErr)
			matched := lastErr != nil && failureTypeMatches(failureType, current.FailureTypes)
			output := model.RouteOutputOtherwise
			if matched {
				output = model.RouteOutputMatch
			}
			next, ok := routeBlueprintEdgeNext(lookup, current.ID, output)
			if !ok {
				return types.NewError(fmt.Errorf("route blueprint failure decision %s output %s is not connected", current.ID, output), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
			}
			current = nodes[next.To]
		case model.RouteNodeTypeChannelCall:
			channelSteps++
			if channelSteps > 64 {
				return types.NewError(errors.New("route blueprint exceeded maximum channel attempts"), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
			}
			attemptErr, _ := executeBlueprintChannelCall(c, relayInfo, relayFormat, *current, step)
			if attemptErr == nil {
				return nil
			}
			lastErr = attemptErr
			next, ok := routeBlueprintEdgeNext(lookup, current.ID, model.RouteOutputFailure)
			if !ok {
				return lastErr
			}
			current = nodes[next.To]
		case model.RouteNodeTypeReturnResult:
			if lastErr != nil {
				return lastErr
			}
			return nil
		default:
			return types.NewError(fmt.Errorf("unknown route blueprint node type: %s", current.Type), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
		}
	}
	return types.NewError(errors.New("route blueprint execution exceeded maximum steps"), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
}

func tryExecuteRouteBlueprint(c *gin.Context, relayInfo *relaycommon.RelayInfo, relayFormat types.RelayFormat) (bool, *types.NewAPIError) {
	if !isWorkflowTextRequest(c, relayInfo, relayFormat) {
		return false, nil
	}
	group := relayInfo.UsingGroup
	if group == "" {
		group = relayInfo.TokenGroup
	}
	if group == "" || group == "auto" {
		return false, nil
	}
	bp, cfg, err := model.GetEnabledRouteBlueprint(group)
	if err != nil {
		logger.LogWarn(c, fmt.Sprintf("route blueprint for group %s is invalid, fallback to legacy routing: %v", group, err))
		return false, nil
	}
	if bp == nil || cfg == nil {
		return false, nil
	}
	routeBlueprintInfof("execute route blueprint %s for group %s", bp.Name, group)
	return true, executeRouteBlueprint(c, relayInfo, relayFormat, cfg)
}

var _ = math.MaxFloat64
