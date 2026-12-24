package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"gorm.io/gorm"
)

const (
	RouteBlueprintVersion  = 1
	RouteBlueprintMaxSize  = 262144
	RouteBlueprintMaxNodes = 256
	RouteBlueprintMaxEdges = 1024

	RouteNodeTypeGroupRequest    = "group_request"
	RouteNodeTypeStreamDecision  = "stream_decision"
	RouteNodeTypeChannelCall     = "channel_call"
	RouteNodeTypeFailureDecision = "failure_decision"
	RouteNodeTypeInsertPrompt    = "insert_prompt"
	RouteNodeTypeWeightedSplit   = "weighted_split"
	RouteNodeTypeConditionRouter = "condition_router"
	RouteNodeTypeReturnResult    = "return_result"

	RouteOutputDefault   = "out"
	RouteOutputStream    = "stream"
	RouteOutputNonStream = "non_stream"
	RouteOutputSuccess   = "success"
	RouteOutputFailure   = "failure"
	RouteOutputMatch     = "match"
	RouteOutputOtherwise = "otherwise"

	RouteFailureRetryable   = "retryable_failure"
	RouteFailureRateLimited = "rate_limited"
	RouteFailureTimeout     = "timeout"
	RouteFailureUpstream    = "upstream_server_error"
)

type RouteBlueprint struct {
	Id        int    `json:"id" gorm:"primaryKey"`
	Group     string `json:"group" gorm:"column:group_name;type:varchar(64);uniqueIndex;not null"`
	Name      string `json:"name" gorm:"type:varchar(128);default:''"`
	Enabled   bool   `json:"enabled" gorm:"default:false"`
	Config    string `json:"config" gorm:"type:text"`
	CreatedAt int64  `json:"created_at" gorm:"bigint;default:0"`
	UpdatedAt int64  `json:"updated_at" gorm:"bigint;default:0"`
}

type RouteBlueprintPoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type RouteBlueprintBranch struct {
	Handle   string  `json:"handle,omitempty"`
	Field    string  `json:"field,omitempty"`
	Operator string  `json:"operator,omitempty"`
	Value    string  `json:"value,omitempty"`
	Weight   float64 `json:"weight,omitempty"`
}

type RouteBlueprintNode struct {
	ID                  string                 `json:"id"`
	Type                string                 `json:"type"`
	Name                string                 `json:"name,omitempty"`
	Position            RouteBlueprintPoint    `json:"position,omitempty"`
	ChannelID           int                    `json:"channel_id,omitempty"`
	FirstTokenTimeoutMs int                    `json:"first_token_timeout_ms,omitempty"`
	BillingMultiplier   *float64               `json:"billing_multiplier,omitempty"`
	Prompt              string                 `json:"prompt,omitempty"`
	FailureTypes        []string               `json:"failure_types,omitempty"`
	Branches            []RouteBlueprintBranch `json:"branches,omitempty"`
}

type RouteBlueprintEdge struct {
	ID         string  `json:"id,omitempty"`
	From       string  `json:"from"`
	To         string  `json:"to"`
	FromOutput string  `json:"from_output,omitempty"`
	Weight     float64 `json:"weight,omitempty"`
}

type RouteBlueprintConfig struct {
	Version int                  `json:"version"`
	Nodes   []RouteBlueprintNode `json:"nodes"`
	Edges   []RouteBlueprintEdge `json:"edges"`
}

type RouteBlueprintValidationResult struct {
	Valid  bool     `json:"valid"`
	Errors []string `json:"errors,omitempty"`
}

type WorkflowRuleContext struct {
	Model       string
	Stream      bool
	RequestPath string
	UserGroup   string
	TokenGroup  string
	Header      http.Header
	Body        map[string]any
}

func (c *RouteBlueprint) TableName() string {
	return "route_blueprints"
}

func defaultRouteOutput(output string) string {
	if strings.TrimSpace(output) == "" {
		return RouteOutputDefault
	}
	return strings.TrimSpace(output)
}

func validRouteNodeType(nodeType string) bool {
	switch nodeType {
	case RouteNodeTypeGroupRequest, RouteNodeTypeStreamDecision, RouteNodeTypeChannelCall,
		RouteNodeTypeFailureDecision, RouteNodeTypeInsertPrompt, RouteNodeTypeWeightedSplit,
		RouteNodeTypeConditionRouter, RouteNodeTypeReturnResult:
		return true
	default:
		return false
	}
}

func validConditionOperator(op string) bool {
	switch strings.ToLower(strings.TrimSpace(op)) {
	case "eq", "ne", "contains", "not_contains", "starts_with", "ends_with",
		"regex", "in", "not_in", "gt", "gte", "lt", "lte", "exists", "not_exists":
		return true
	default:
		return false
	}
}

func normalizeRouteBlueprintConfig(cfg *RouteBlueprintConfig) {
	if cfg.Version == 0 {
		cfg.Version = RouteBlueprintVersion
	}
	for i := range cfg.Nodes {
		cfg.Nodes[i].ID = strings.TrimSpace(cfg.Nodes[i].ID)
		cfg.Nodes[i].Type = strings.ToLower(strings.TrimSpace(cfg.Nodes[i].Type))
		if cfg.Nodes[i].Branches != nil {
			for j := range cfg.Nodes[i].Branches {
				if strings.TrimSpace(cfg.Nodes[i].Branches[j].Handle) == "" {
					cfg.Nodes[i].Branches[j].Handle = fmt.Sprintf("branch_%d", j)
				}
				cfg.Nodes[i].Branches[j].Operator = strings.ToLower(strings.TrimSpace(cfg.Nodes[i].Branches[j].Operator))
			}
		}
	}
	for i := range cfg.Edges {
		cfg.Edges[i].From = strings.TrimSpace(cfg.Edges[i].From)
		cfg.Edges[i].To = strings.TrimSpace(cfg.Edges[i].To)
		cfg.Edges[i].FromOutput = defaultRouteOutput(cfg.Edges[i].FromOutput)
	}
}

func routeNodeOutputs(node *RouteBlueprintNode) []string {
	switch node.Type {
	case RouteNodeTypeGroupRequest, RouteNodeTypeInsertPrompt:
		return []string{RouteOutputDefault}
	case RouteNodeTypeStreamDecision:
		return []string{RouteOutputStream, RouteOutputNonStream}
	case RouteNodeTypeChannelCall:
		return []string{RouteOutputSuccess, RouteOutputFailure}
	case RouteNodeTypeFailureDecision:
		return []string{RouteOutputMatch, RouteOutputOtherwise}
	case RouteNodeTypeConditionRouter:
		out := make([]string, 0, len(node.Branches)+1)
		for _, b := range node.Branches {
			out = append(out, b.Handle)
		}
		return append(out, RouteOutputOtherwise)
	case RouteNodeTypeWeightedSplit:
		return nil
	case RouteNodeTypeReturnResult:
		return []string{}
	default:
		return nil
	}
}

func ValidateRouteBlueprintConfig(cfg *RouteBlueprintConfig) RouteBlueprintValidationResult {
	result := RouteBlueprintValidationResult{Valid: true}
	if cfg != nil {
		normalizeRouteBlueprintConfig(cfg)
	}
	add := func(format string, args ...any) {
		result.Valid = false
		result.Errors = append(result.Errors, fmt.Sprintf(format, args...))
	}
	if cfg == nil {
		add("蓝图配置不能为空")
		return result
	}
	if cfg.Version != RouteBlueprintVersion {
		add("不支持的蓝图版本: %d", cfg.Version)
	}
	if len(cfg.Nodes) == 0 {
		add("蓝图至少需要一个节点")
	}
	if len(cfg.Nodes) > RouteBlueprintMaxNodes {
		add("蓝图节点数量超过限制: %d", RouteBlueprintMaxNodes)
	}
	if len(cfg.Edges) > RouteBlueprintMaxEdges {
		add("蓝图连线数量超过限制: %d", RouteBlueprintMaxEdges)
	}
	raw, err := json.Marshal(cfg)
	if err != nil || len(raw) > RouteBlueprintMaxSize {
		add("蓝图大小超过限制: %d 字节", RouteBlueprintMaxSize)
	}

	nodes := make(map[string]*RouteBlueprintNode, len(cfg.Nodes))
	groupRequestCount := 0
	returnCount := 0
	validFailureTypes := map[string]bool{
		RouteFailureRetryable: true, RouteFailureRateLimited: true,
		RouteFailureTimeout: true, RouteFailureUpstream: true, "all": true,
	}
	for i := range cfg.Nodes {
		node := &cfg.Nodes[i]
		if node.ID == "" {
			add("第 %d 个节点缺少 id", i+1)
			continue
		}
		if _, exists := nodes[node.ID]; exists {
			add("节点 id 重复: %s", node.ID)
			continue
		}
		nodes[node.ID] = node
		if !validRouteNodeType(node.Type) {
			add("节点 %s 类型无效: %s", node.ID, node.Type)
			continue
		}
		switch node.Type {
		case RouteNodeTypeGroupRequest:
			groupRequestCount++
		case RouteNodeTypeReturnResult:
			returnCount++
		case RouteNodeTypeChannelCall:
			if node.ChannelID <= 0 {
				add("渠道调用节点 %s 未选择渠道", node.ID)
			}
			if node.FirstTokenTimeoutMs < 0 {
				add("渠道调用节点 %s 首 Token 超时不能为负数", node.ID)
			}
			if node.BillingMultiplier != nil && (math.IsNaN(*node.BillingMultiplier) || math.IsInf(*node.BillingMultiplier, 0) || *node.BillingMultiplier < 0) {
				add("渠道调用节点 %s 的渠道倍率无效", node.ID)
			}
		case RouteNodeTypeInsertPrompt:
			if strings.TrimSpace(node.Prompt) == "" {
				add("提示词节点 %s 的内容不能为空", node.ID)
			}
		case RouteNodeTypeFailureDecision:
			for _, failureType := range node.FailureTypes {
				if !validFailureTypes[strings.ToLower(strings.TrimSpace(failureType))] {
					add("失败判断节点 %s 包含未知失败类型: %s", node.ID, failureType)
				}
			}
		case RouteNodeTypeConditionRouter:
			if len(node.Branches) == 0 {
				add("条件路由节点 %s 至少需要一个分支", node.ID)
			}
			handles := map[string]bool{}
			for j, branch := range node.Branches {
				if strings.TrimSpace(branch.Handle) == "" {
					add("条件路由节点 %s 的第 %d 个分支缺少 handle", node.ID, j+1)
				} else if handles[branch.Handle] {
					add("条件路由节点 %s 的分支 handle 重复: %s", node.ID, branch.Handle)
				}
				handles[branch.Handle] = true
				if strings.TrimSpace(branch.Field) == "" {
					add("条件路由节点 %s 的第 %d 个分支缺少条件字段", node.ID, j+1)
				}
				if !validConditionOperator(branch.Operator) {
					add("条件路由节点 %s 的第 %d 个分支比较符无效: %s", node.ID, j+1, branch.Operator)
				}
				if strings.EqualFold(branch.Operator, "exists") || strings.EqualFold(branch.Operator, "not_exists") {
					// value may be empty
				} else if strings.TrimSpace(branch.Value) == "" && !strings.EqualFold(branch.Operator, "eq") {
					add("条件路由节点 %s 的第 %d 个分支缺少比较值", node.ID, j+1)
				}
			}
			if handles[RouteOutputOtherwise] {
				add("条件路由节点 %s 的分支 handle 不能使用保留名 otherwise", node.ID)
			}
		}
	}
	if groupRequestCount == 0 {
		add("缺少分组请求入口节点")
	}
	if groupRequestCount > 1 {
		add("分组请求入口节点只能有一个")
	}
	if returnCount == 0 {
		add("请添加返回结果节点")
	}

	edgesByFrom := make(map[string]map[string]int)
	adj := make(map[string][]string)
	rev := make(map[string][]string)
	for i, edge := range cfg.Edges {
		from := nodes[edge.From]
		to := nodes[edge.To]
		if from == nil {
			add("第 %d 条连线引用了不存在的起点: %s", i+1, edge.From)
			continue
		}
		if to == nil {
			add("第 %d 条连线引用了不存在的终点: %s", i+1, edge.To)
			continue
		}
		if edge.From == edge.To {
			add("第 %d 条连线不能连接节点自身: %s", i+1, edge.From)
			continue
		}
		output := defaultRouteOutput(edge.FromOutput)
		if cfgEdge := from; cfgEdge.Type == RouteNodeTypeReturnResult {
			add("返回结果节点 %s 不能有输出连线", from.ID)
		}
		if edge.Weight < 0 || math.IsNaN(edge.Weight) || math.IsInf(edge.Weight, 0) {
			add("第 %d 条连线权重无效", i+1)
		}
		if edgesByFrom[edge.From] == nil {
			edgesByFrom[edge.From] = make(map[string]int)
		}
		edgesByFrom[edge.From][output]++
		adj[edge.From] = append(adj[edge.From], edge.To)
		rev[edge.To] = append(rev[edge.To], edge.From)
	}

	for _, node := range cfg.Nodes {
		if !validRouteNodeType(node.Type) {
			continue
		}
		outgoing := edgesByFrom[node.ID]
		if node.Type == RouteNodeTypeWeightedSplit {
			if len(outgoing) == 0 {
				add("加权分流节点 %s 至少需要一条输出连线", node.ID)
			}
			continue
		}
		for _, output := range routeNodeOutputs(&node) {
			if outgoing[output] == 0 {
				add("节点 %s 的输出 %s 尚未连接", node.ID, output)
			}
		}
		allowed := map[string]bool{}
		for _, o := range routeNodeOutputs(&node) {
			allowed[o] = true
		}
		if node.Type == RouteNodeTypeWeightedSplit {
			for output := range outgoing {
				_ = output
			}
		} else {
			for output := range outgoing {
				if !allowed[output] {
					add("节点 %s 的输出 %s 无效", node.ID, output)
				}
			}
		}
	}

	var start *RouteBlueprintNode
	returnNodes := make([]*RouteBlueprintNode, 0)
	for i := range cfg.Nodes {
		node := &cfg.Nodes[i]
		if node.Type == RouteNodeTypeGroupRequest {
			start = node
		}
		if node.Type == RouteNodeTypeReturnResult {
			returnNodes = append(returnNodes, node)
		}
	}
	if start != nil {
		visited := map[string]bool{}
		queue := []string{start.ID}
		visited[start.ID] = true
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			for _, next := range adj[cur] {
				if !visited[next] {
					visited[next] = true
					queue = append(queue, next)
				}
			}
		}
		for _, node := range cfg.Nodes {
			if !visited[node.ID] {
				add("节点 %s 不可达", node.ID)
			}
		}
	}
	for _, ret := range returnNodes {
		visited := map[string]bool{}
		queue := []string{ret.ID}
		visited[ret.ID] = true
		hasChannel := false
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			for _, prev := range rev[cur] {
				if !visited[prev] {
					visited[prev] = true
					if nodes[prev] != nil && nodes[prev].Type == RouteNodeTypeChannelCall {
						hasChannel = true
					}
					queue = append(queue, prev)
				}
			}
		}
		if !hasChannel {
			add("返回结果节点 %s 前需要连接渠道调用", ret.ID)
		}
	}
	return result
}

func ParseRouteBlueprintConfig(raw string) (*RouteBlueprintConfig, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("蓝图配置为空")
	}
	if len(raw) > RouteBlueprintMaxSize {
		return nil, fmt.Errorf("蓝图大小超过限制: %d 字节", RouteBlueprintMaxSize)
	}
	cfg := &RouteBlueprintConfig{}
	if err := json.Unmarshal([]byte(raw), cfg); err != nil {
		return nil, fmt.Errorf("蓝图 JSON 无效: %w", err)
	}
	normalizeRouteBlueprintConfig(cfg)
	res := ValidateRouteBlueprintConfig(cfg)
	if !res.Valid {
		return nil, errors.New(strings.Join(res.Errors, "; "))
	}
	return cfg, nil
}

func GetRouteBlueprint(group string) (*RouteBlueprint, error) {
	group = strings.TrimSpace(group)
	if group == "" {
		return nil, errors.New("分组不能为空")
	}
	var bp RouteBlueprint
	err := DB.Where("group_name = ?", group).First(&bp).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &bp, nil
}

func ListRouteBlueprints() ([]RouteBlueprint, error) {
	var bps []RouteBlueprint
	if err := DB.Order("group_name asc").Find(&bps).Error; err != nil {
		return nil, err
	}
	return bps, nil
}

func GetEnabledRouteBlueprint(group string) (*RouteBlueprint, *RouteBlueprintConfig, error) {
	bp, err := GetRouteBlueprint(group)
	if err != nil || bp == nil || !bp.Enabled {
		return nil, nil, err
	}
	cfg, err := ParseRouteBlueprintConfig(bp.Config)
	if err != nil {
		return bp, nil, err
	}
	return bp, cfg, nil
}

func SaveRouteBlueprint(group, name string, enabled bool, cfg *RouteBlueprintConfig) (*RouteBlueprint, error) {
	group = strings.TrimSpace(group)
	if group == "" {
		return nil, errors.New("分组不能为空")
	}
	if cfg == nil {
		return nil, errors.New("蓝图配置不能为空")
	}
	normalizeRouteBlueprintConfig(cfg)
	res := ValidateRouteBlueprintConfig(cfg)
	if !res.Valid {
		return nil, errors.New(strings.Join(res.Errors, "; "))
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	existing, err := GetRouteBlueprint(group)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		existing = &RouteBlueprint{Group: group, CreatedAt: now}
	}
	existing.Name = strings.TrimSpace(name)
	existing.Enabled = enabled
	existing.Config = string(raw)
	existing.UpdatedAt = now
	if existing.Id == 0 {
		if err := DB.Create(existing).Error; err != nil {
			return nil, err
		}
	} else {
		if err := DB.Model(existing).Select("name", "enabled", "config", "updated_at").Updates(existing).Error; err != nil {
			return nil, err
		}
	}
	InvalidatePricingCache()
	return existing, nil
}

func SetRouteBlueprintEnabled(group string, enabled bool) error {
	group = strings.TrimSpace(group)
	bp, err := GetRouteBlueprint(group)
	if err != nil {
		return err
	}
	if bp == nil {
		return errors.New("蓝图不存在")
	}
	if enabled {
		if _, err := ParseRouteBlueprintConfig(bp.Config); err != nil {
			return err
		}
	}
	if err := DB.Model(&RouteBlueprint{}).Where("id = ?", bp.Id).Updates(map[string]any{
		"enabled": enabled, "updated_at": time.Now().Unix(),
	}).Error; err != nil {
		return err
	}
	InvalidatePricingCache()
	return nil
}

func DeleteRouteBlueprint(group string) error {
	group = strings.TrimSpace(group)
	if err := DB.Where("group_name = ?", group).Delete(&RouteBlueprint{}).Error; err != nil {
		return err
	}
	InvalidatePricingCache()
	return nil
}

func workflowRatioAdd(m map[string]map[string][2]float64, modelName, group string, ratios []float64) {
	if len(ratios) == 0 || modelName == "" || group == "" {
		return
	}
	mg := m[modelName]
	if mg == nil {
		mg = make(map[string][2]float64)
		m[modelName] = mg
	}
	for _, r := range ratios {
		if math.IsNaN(r) || math.IsInf(r, 0) || r < 0 {
			continue
		}
		cur, ok := mg[group]
		if !ok {
			mg[group] = [2]float64{r, r}
			continue
		}
		if r < cur[0] {
			cur[0] = r
		}
		if r > cur[1] {
			cur[1] = r
		}
		mg[group] = cur
	}
}

func channelWorkflowRatioOptions(channel *Channel, groupRatio float64, nodeOverride *float64) []float64 {
	if nodeOverride != nil && !math.IsNaN(*nodeOverride) && !math.IsInf(*nodeOverride, 0) && *nodeOverride >= 0 {
		return []float64{*nodeOverride}
	}
	if groupRatio < 0 || math.IsNaN(groupRatio) || math.IsInf(groupRatio, 0) {
		groupRatio = 1
	}
	settings := channel.GetOtherSettings()
	ratios := make([]float64, 0, len(settings.BillingMultiplierRules)+2)
	for _, rule := range settings.BillingMultiplierRules {
		if !math.IsNaN(rule.Multiplier) && !math.IsInf(rule.Multiplier, 0) && rule.Multiplier >= 0 {
			ratios = append(ratios, rule.Multiplier)
		}
	}
	fallback := groupRatio
	if settings.BillingMultiplier != nil && !math.IsNaN(*settings.BillingMultiplier) && !math.IsInf(*settings.BillingMultiplier, 0) && *settings.BillingMultiplier >= 0 {
		fallback = *settings.BillingMultiplier
	}
	ratios = append(ratios, fallback)
	return ratios
}

func ComputeWorkflowRatioRanges() map[string]map[string][2]float64 {
	var bps []RouteBlueprint
	if err := DB.Where("enabled = ?", true).Find(&bps).Error; err != nil || len(bps) == 0 {
		return nil
	}
	var abilities []Ability
	if err := DB.Where("enabled = ?", true).Find(&abilities).Error; err != nil {
		return nil
	}
	type groupAbility struct {
		channels map[int]map[string]bool
	}
	abilByGroup := make(map[string]*groupAbility)
	channelIDs := make([]int, 0)
	seenChannelIDs := make(map[int]bool)
	for _, ability := range abilities {
		ga := abilByGroup[ability.Group]
		if ga == nil {
			ga = &groupAbility{channels: make(map[int]map[string]bool)}
			abilByGroup[ability.Group] = ga
		}
		if ga.channels[ability.ChannelId] == nil {
			ga.channels[ability.ChannelId] = make(map[string]bool)
		}
		ga.channels[ability.ChannelId][ability.Model] = true
		if !seenChannelIDs[ability.ChannelId] {
			seenChannelIDs[ability.ChannelId] = true
			channelIDs = append(channelIDs, ability.ChannelId)
		}
	}
	if len(channelIDs) == 0 {
		return nil
	}
	var channels []Channel
	if err := DB.Where("id IN ?", channelIDs).Find(&channels).Error; err != nil {
		return nil
	}
	channelByID := make(map[int]*Channel, len(channels))
	for i := range channels {
		channelByID[channels[i].Id] = &channels[i]
	}
	ranges := make(map[string]map[string][2]float64)
	for _, bp := range bps {
		ga := abilByGroup[bp.Group]
		if ga == nil {
			continue
		}
		cfg, err := ParseRouteBlueprintConfig(bp.Config)
		if err != nil {
			continue
		}
		groupRatio := ratio_setting.GetGroupRatio(bp.Group)
		for _, node := range cfg.Nodes {
			if node.Type != RouteNodeTypeChannelCall || node.ChannelID <= 0 {
				continue
			}
			channel := channelByID[node.ChannelID]
			if channel == nil || channel.Status != common.ChannelStatusEnabled {
				continue
			}
			models := ga.channels[channel.Id]
			if len(models) == 0 {
				continue
			}
			ratios := channelWorkflowRatioOptions(channel, groupRatio, node.BillingMultiplier)
			for modelName := range models {
				workflowRatioAdd(ranges, modelName, bp.Group, ratios)
			}
		}
	}
	return ranges
}

func applyWorkflowRatioRanges(pricing []Pricing) {
	ranges := ComputeWorkflowRatioRanges()
	if len(ranges) == 0 {
		return
	}
	for i := range pricing {
		if groupRanges, ok := ranges[pricing[i].ModelName]; ok {
			pricing[i].WorkflowRatioRanges = groupRanges
		}
	}
}

func workflowFieldValue(field string, rc WorkflowRuleContext) (string, bool) {
	field = strings.TrimSpace(field)
	lower := strings.ToLower(field)
	switch {
	case lower == "model":
		return rc.Model, true
	case lower == "stream":
		return strconv.FormatBool(rc.Stream), true
	case lower == "request_path" || lower == "path":
		return rc.RequestPath, true
	case lower == "user_group":
		return rc.UserGroup, true
	case lower == "token_group":
		return rc.TokenGroup, true
	case strings.HasPrefix(lower, "header."):
		name := field[len("header."):]
		if rc.Header == nil {
			return "", false
		}
		v := rc.Header.Get(name)
		return v, v != ""
	case strings.HasPrefix(lower, "body."):
		path := strings.Split(field[len("body."):], ".")
		var current any = rc.Body
		for _, part := range path {
			m, ok := current.(map[string]any)
			if !ok {
				return "", false
			}
			current, ok = m[part]
			if !ok {
				return "", false
			}
		}
		if current == nil {
			return "", false
		}
		switch v := current.(type) {
		case string:
			return v, true
		case bool:
			return strconv.FormatBool(v), true
		case float64:
			if v == math.Trunc(v) {
				return strconv.FormatInt(int64(v), 10), true
			}
			return strconv.FormatFloat(v, 'f', -1, 64), true
		default:
			b, err := json.Marshal(v)
			if err != nil {
				return fmt.Sprint(v), true
			}
			return string(b), true
		}
	}
	return "", false
}

func matchWorkflowOperator(actual string, exists bool, operator, expected string) bool {
	op := strings.ToLower(strings.TrimSpace(operator))
	if op == "" {
		op = "eq"
	}
	if op == "exists" {
		return exists
	}
	if op == "not_exists" {
		return !exists
	}
	if !exists {
		actual = ""
	}
	switch op {
	case "eq":
		return actual == expected
	case "ne":
		return actual != expected
	case "contains":
		return strings.Contains(actual, expected)
	case "not_contains":
		return !strings.Contains(actual, expected)
	case "starts_with":
		return strings.HasPrefix(actual, expected)
	case "ends_with":
		return strings.HasSuffix(actual, expected)
	case "regex":
		re, err := regexp.Compile(expected)
		return err == nil && re.MatchString(actual)
	case "in":
		parts := strings.Split(expected, ",")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		return slices.Contains(parts, actual)
	case "not_in":
		parts := strings.Split(expected, ",")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		return !slices.Contains(parts, actual)
	case "gt", "gte", "lt", "lte":
		a, errA := strconv.ParseFloat(strings.TrimSpace(actual), 64)
		b, errB := strconv.ParseFloat(strings.TrimSpace(expected), 64)
		if errA != nil || errB != nil {
			return false
		}
		switch op {
		case "gt":
			return a > b
		case "gte":
			return a >= b
		case "lt":
			return a < b
		default:
			return a <= b
		}
	}
	return false
}

func MatchWorkflowCondition(field, operator, value string, rc WorkflowRuleContext) bool {
	actual, exists := workflowFieldValue(field, rc)
	return matchWorkflowOperator(actual, exists, operator, value)
}

func ResolveChannelWorkflowRatio(channel *Channel, groupRatio float64, nodeOverride *float64, rc WorkflowRuleContext) float64 {
	if nodeOverride != nil && !math.IsNaN(*nodeOverride) && !math.IsInf(*nodeOverride, 0) && *nodeOverride >= 0 {
		return *nodeOverride
	}
	if groupRatio < 0 || math.IsNaN(groupRatio) || math.IsInf(groupRatio, 0) {
		groupRatio = 1
	}
	if channel != nil {
		settings := channel.GetOtherSettings()
		for _, rule := range settings.BillingMultiplierRules {
			if math.IsNaN(rule.Multiplier) || math.IsInf(rule.Multiplier, 0) || rule.Multiplier < 0 {
				continue
			}
			if MatchWorkflowCondition(rule.Field, rule.Operator, rule.Value, rc) {
				return rule.Multiplier
			}
		}
		if settings.BillingMultiplier != nil && !math.IsNaN(*settings.BillingMultiplier) && !math.IsInf(*settings.BillingMultiplier, 0) && *settings.BillingMultiplier >= 0 {
			return *settings.BillingMultiplier
		}
	}
	return groupRatio
}

func ValidateChannelBillingSettings(settings *dto.ChannelOtherSettings) error {
	if settings == nil {
		return nil
	}
	if settings.BillingMultiplier != nil && (math.IsNaN(*settings.BillingMultiplier) || math.IsInf(*settings.BillingMultiplier, 0) || *settings.BillingMultiplier < 0) {
		return errors.New("channel billing_multiplier must be a non-negative number")
	}
	for i, rule := range settings.BillingMultiplierRules {
		if !validConditionOperator(rule.Operator) {
			return fmt.Errorf("channel billing_multiplier_rules[%d]: invalid operator %q", i, rule.Operator)
		}
		if strings.TrimSpace(rule.Field) == "" {
			return fmt.Errorf("channel billing_multiplier_rules[%d]: field is required", i)
		}
		if math.IsNaN(rule.Multiplier) || math.IsInf(rule.Multiplier, 0) || rule.Multiplier < 0 {
			return fmt.Errorf("channel billing_multiplier_rules[%d]: multiplier must be a non-negative number", i)
		}
	}
	return nil
}
