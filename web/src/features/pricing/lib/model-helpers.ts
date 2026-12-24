/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { EXCLUDED_GROUPS, FILTER_ALL, QUOTA_TYPE_VALUES } from '../constants'
import type { PricingModel } from '../types'

// ----------------------------------------------------------------------------
// Model Helper Utilities
// ----------------------------------------------------------------------------

/**
 * Get available groups for a model
 */
export function getAvailableGroups(
  model: PricingModel,
  usableGroup: Record<string, { desc: string; ratio: number }>
): string[] {
  const modelEnableGroups = Array.isArray(model.enable_groups)
    ? model.enable_groups
    : []

  return Object.keys(usableGroup)
    .filter((g) => !EXCLUDED_GROUPS.includes(g))
    .filter((g) => modelEnableGroups.includes(g))
}

/**
 * Read a configured group ratio while preserving valid zero ratios.
 */
export function getConfiguredGroupRatio(
  groupRatio: Record<string, number>,
  group: string
): number {
  const ratio = groupRatio[group]
  return typeof ratio === 'number' && Number.isFinite(ratio) ? ratio : 1
}

export type RatioRange = [number, number]

/**
 * Return the configured workflow ratio range for a model group. Legacy models
 * without route-blueprint ratios fall back to the group ratio as a single
 * value.
 */
export function getWorkflowRatioRange(
  model: PricingModel,
  group: string | undefined,
  groupRatio: Record<string, number> = model.group_ratio || {}
): RatioRange | null {
  if (!group) return null
  const configured = model.workflow_ratio_ranges?.[group]
  if (
    Array.isArray(configured) &&
    configured.length >= 2 &&
    Number.isFinite(configured[0]) &&
    Number.isFinite(configured[1])
  ) {
    const min = Math.min(configured[0], configured[1])
    const max = Math.max(configured[0], configured[1])
    return [min, max]
  }
  if (group in groupRatio) {
    const ratio = getConfiguredGroupRatio(groupRatio, group)
    return [ratio, ratio]
  }
  return null
}

/**
 * Resolve the displayed ratio range across the selected group (or all
 * available groups). Mirrors the route-blueprint display rule: when no group
 * is selected, use the lowest ratio and the widest upper bound among groups
 * that share that lowest ratio.
 */
export function getDisplayGroupRatioRange(
  model: PricingModel,
  selectedGroup?: string
): RatioRange {
  const modelEnableGroups = Array.isArray(model.enable_groups)
    ? model.enable_groups
    : []
  const groupRatio = model.group_ratio || {}

  if (
    selectedGroup &&
    selectedGroup !== FILTER_ALL &&
    modelEnableGroups.includes(selectedGroup)
  ) {
    return getWorkflowRatioRange(model, selectedGroup, groupRatio) ?? [1, 1]
  }

  if (modelEnableGroups.length === 0) return [1, 1]

  let minRatio = Number.POSITIVE_INFINITY
  for (const group of modelEnableGroups) {
    const range = getWorkflowRatioRange(model, group, groupRatio)
    if (range && range[0] < minRatio) minRatio = range[0]
  }
  if (minRatio === Number.POSITIVE_INFINITY) return [1, 1]
  let maxRatio = minRatio
  for (const group of modelEnableGroups) {
    const range = getWorkflowRatioRange(model, group, groupRatio)
    if (range && range[0] === minRatio && range[1] > maxRatio) {
      maxRatio = range[1]
    }
  }
  return [minRatio, maxRatio]
}

export function formatWorkflowRatioRange(
  ratio: number | RatioRange | null | undefined
): string {
  if (ratio == null) return '-'
  const range: RatioRange = Array.isArray(ratio)
    ? [ratio[0], ratio[1]]
    : [ratio, ratio]
  const min = range[0]
  const max = range[1]
  if (!Number.isFinite(min) || !Number.isFinite(max)) return '-'
  if (min === max) {
    return `${formatRatioNumber(min)}x`
  }
  return `[${formatRatioNumber(min)}, ${formatRatioNumber(max)}]x`
}

function formatRatioNumber(ratio: number): string {
  if (ratio % 1 === 0) return String(ratio)
  return ratio.toFixed(6).replace(/\.?0+$/, '')
}

/**
 * Resolve the group ratio used by model square summary prices.
 *
 * When no specific group is selected, the model square shows the best price
 * available to the viewer. When a group filter is active, it shows that
 * group's price instead. Workflow ratio ranges use their lower bound for the
 * primary formatted value and expose formattedRange for the upper bound.
 */
export function getDisplayGroupRatio(
  model: PricingModel,
  selectedGroup?: string
): number {
  return getDisplayGroupRatioRange(model, selectedGroup)[0]
}

/**
 * Replace model placeholder in endpoint path
 */
export function replaceModelInPath(path: string, modelName: string): string {
  return path.replaceAll('{model}', modelName)
}

/**
 * Check if model is token-based pricing
 */
export function isTokenBasedModel(model: PricingModel): boolean {
  return model.quota_type === QUOTA_TYPE_VALUES.TOKEN
}
