package controller

import (
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
)

type routeBlueprintView struct {
	Group        string          `json:"group"`
	Name         string          `json:"name"`
	Enabled      bool            `json:"enabled"`
	Config       json.RawMessage `json:"config,omitempty"`
	HasBlueprint bool            `json:"has_blueprint"`
	UpdatedAt    int64           `json:"updated_at,omitempty"`
}

type routeBlueprintSaveRequest struct {
	Group   string          `json:"group"`
	Name    string          `json:"name"`
	Enabled bool            `json:"enabled"`
	Config  json.RawMessage `json:"config"`
}

type routeBlueprintValidateRequest struct {
	Config json.RawMessage `json:"config"`
}

type routeBlueprintToggleRequest struct {
	Group   string `json:"group"`
	Enabled bool   `json:"enabled"`
}

func routeBlueprintGroups() []string {
	set := map[string]bool{}
	for group := range ratio_setting.GetGroupRatioCopy() {
		set[group] = true
	}
	if bps, err := model.ListRouteBlueprints(); err == nil {
		for _, bp := range bps {
			set[bp.Group] = true
		}
	}
	groups := make([]string, 0, len(set))
	for group := range set {
		groups = append(groups, group)
	}
	sort.Strings(groups)
	return groups
}

func buildRouteBlueprintView(bp *model.RouteBlueprint) routeBlueprintView {
	view := routeBlueprintView{Group: bp.Group, Name: bp.Name, Enabled: bp.Enabled, HasBlueprint: true, UpdatedAt: bp.UpdatedAt}
	if strings.TrimSpace(bp.Config) != "" && json.Valid([]byte(bp.Config)) {
		view.Config = json.RawMessage(bp.Config)
	}
	return view
}

func GetRouteBlueprints(c *gin.Context) {
	bps, err := model.ListRouteBlueprints()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	byGroup := make(map[string]routeBlueprintView, len(bps))
	for i := range bps {
		view := buildRouteBlueprintView(&bps[i])
		byGroup[bps[i].Group] = view
	}
	groups := routeBlueprintGroups()
	views := make([]routeBlueprintView, 0, len(groups))
	for _, group := range groups {
		if view, ok := byGroup[group]; ok {
			views = append(views, view)
		} else {
			views = append(views, routeBlueprintView{Group: group, HasBlueprint: false})
		}
	}
	common.ApiSuccess(c, gin.H{
		"groups":     groups,
		"blueprints": views,
	})
}

func ValidateRouteBlueprint(c *gin.Context) {
	var req routeBlueprintValidateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	cfg := &model.RouteBlueprintConfig{}
	if len(req.Config) == 0 || !json.Valid(req.Config) {
		common.ApiSuccess(c, model.RouteBlueprintValidationResult{Valid: false, Errors: []string{"蓝图 JSON 无效"}})
		return
	}
	if err := json.Unmarshal(req.Config, cfg); err != nil {
		common.ApiSuccess(c, model.RouteBlueprintValidationResult{Valid: false, Errors: []string{err.Error()}})
		return
	}
	res := model.ValidateRouteBlueprintConfig(cfg)
	common.ApiSuccess(c, gin.H{"valid": res.Valid, "errors": res.Errors, "config": cfg})
}

func SaveRouteBlueprint(c *gin.Context) {
	var req routeBlueprintSaveRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	if len(req.Config) == 0 || !json.Valid(req.Config) {
		common.ApiError(c, errors.New("蓝图 JSON 无效"))
		return
	}
	cfg := &model.RouteBlueprintConfig{}
	if err := json.Unmarshal(req.Config, cfg); err != nil {
		common.ApiError(c, err)
		return
	}
	saved, err := model.SaveRouteBlueprint(req.Group, req.Name, req.Enabled, cfg)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, buildRouteBlueprintView(saved))
}

func ToggleRouteBlueprint(c *gin.Context) {
	var req routeBlueprintToggleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	if err := model.SetRouteBlueprintEnabled(req.Group, req.Enabled); err != nil {
		common.ApiError(c, err)
		return
	}
	bp, _ := model.GetRouteBlueprint(req.Group)
	if bp == nil {
		common.ApiError(c, errors.New("蓝图不存在"))
		return
	}
	common.ApiSuccess(c, buildRouteBlueprintView(bp))
}

func DeleteRouteBlueprint(c *gin.Context) {
	group := c.Query("group")
	if group == "" {
		group = c.Param("group")
	}
	if err := model.DeleteRouteBlueprint(group); err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": ""})
}

type routeChannelBillingView struct {
	ChannelID              int                      `json:"channel_id"`
	ChannelName            string                   `json:"channel_name"`
	Status                 int                      `json:"status"`
	Models                 string                   `json:"models"`
	BillingMultiplier      *float64                 `json:"billing_multiplier,omitempty"`
	BillingMultiplierRules []dto.ChannelBillingRule `json:"billing_multiplier_rules,omitempty"`
}

type routeChannelBillingSaveRequest struct {
	ChannelID              int                      `json:"channel_id"`
	BillingMultiplier      *float64                 `json:"billing_multiplier,omitempty"`
	BillingMultiplierRules []dto.ChannelBillingRule `json:"billing_multiplier_rules,omitempty"`
}

func GetRouteChannelBillings(c *gin.Context) {
	var channels []model.Channel
	if err := model.DB.Select("id", "name", "status", "models", "settings").Order("id asc").Find(&channels).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	views := make([]routeChannelBillingView, 0, len(channels))
	for i := range channels {
		settings := channels[i].GetOtherSettings()
		views = append(views, routeChannelBillingView{
			ChannelID: channels[i].Id, ChannelName: channels[i].Name,
			Status: channels[i].Status, Models: channels[i].Models,
			BillingMultiplier:      settings.BillingMultiplier,
			BillingMultiplierRules: settings.BillingMultiplierRules,
		})
	}
	common.ApiSuccess(c, views)
}

func SaveRouteChannelBilling(c *gin.Context) {
	var req routeChannelBillingSaveRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	if req.ChannelID <= 0 {
		common.ApiError(c, errors.New("渠道 ID 无效"))
		return
	}
	var channel model.Channel
	if err := model.DB.First(&channel, req.ChannelID).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	settings := channel.GetOtherSettings()
	settings.BillingMultiplier = req.BillingMultiplier
	settings.BillingMultiplierRules = req.BillingMultiplierRules
	if err := model.ValidateChannelBillingSettings(&settings); err != nil {
		common.ApiError(c, err)
		return
	}
	settingsBytes, err := common.Marshal(settings)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if err := model.DB.Model(&model.Channel{}).Where("id = ?", req.ChannelID).Update("settings", string(settingsBytes)).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	model.InvalidatePricingCache()
	common.ApiSuccess(c, routeChannelBillingView{
		ChannelID: channel.Id, ChannelName: channel.Name, Status: channel.Status, Models: channel.Models,
		BillingMultiplier: settings.BillingMultiplier, BillingMultiplierRules: settings.BillingMultiplierRules,
	})
}
