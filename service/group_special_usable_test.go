package service

import (
	"testing"

	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/stretchr/testify/require"
)

func configureSpecialUsableGroupsTest(t *testing.T, usable string, special map[string]map[string]string) {
	t.Helper()
	originalUsable := setting.UserUsableGroups2JSONString()
	originalSpecial := ratio_setting.GetGroupRatioSetting().GroupSpecialUsableGroup.ReadAll()
	t.Cleanup(func() {
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(originalUsable))
		groups := ratio_setting.GetGroupRatioSetting().GroupSpecialUsableGroup
		groups.Clear()
		groups.AddAll(originalSpecial)
	})
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(usable))
	groups := ratio_setting.GetGroupRatioSetting().GroupSpecialUsableGroup
	groups.Clear()
	if special != nil {
		groups.AddAll(special)
	}
}

func TestGetUserUsableGroupsAutoAddsOwnGroupByDefault(t *testing.T) {
	configureSpecialUsableGroupsTest(t, `{"GPT-Codex":"codex"}`, nil)

	groups := GetUserUsableGroups("default")

	require.Contains(t, groups, "default")
	require.Equal(t, "User group", groups["default"])
	require.Contains(t, groups, "GPT-Codex")
}

func TestGetUserUsableGroupsAllowsHiddenOwnGroup(t *testing.T) {
	configureSpecialUsableGroupsTest(t, `{"GPT-Codex":"codex","GPT-鸡蛋":"egg"}`, map[string]map[string]string{
		"default": {
			"-:default": "",
		},
	})

	groups := GetUserUsableGroups("default")

	require.NotContains(t, groups, "default")
	require.Contains(t, groups, "GPT-Codex")
	require.Contains(t, groups, "GPT-鸡蛋")
}

func TestGetUserUsableGroupsExplicitVisibleOwnGroupWinsOverHidden(t *testing.T) {
	configureSpecialUsableGroupsTest(t, `{"GPT-Codex":"codex"}`, map[string]map[string]string{
		"default": {
			"-:default": "",
			"+:default": "Default visible",
		},
	})

	groups := GetUserUsableGroups("default")

	require.Contains(t, groups, "default")
	require.Equal(t, "Default visible", groups["default"])
}

func TestGetUserUsableGroupsHiddenOtherGroupStillKeepsOwnFallback(t *testing.T) {
	configureSpecialUsableGroupsTest(t, `{"GPT-Codex":"codex","GPT-鸡蛋":"egg"}`, map[string]map[string]string{
		"default": {
			"-:GPT-Codex": "",
		},
	})

	groups := GetUserUsableGroups("default")

	require.NotContains(t, groups, "GPT-Codex")
	require.Contains(t, groups, "GPT-鸡蛋")
	require.Contains(t, groups, "default")
}
