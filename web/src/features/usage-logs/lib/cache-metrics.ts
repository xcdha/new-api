import type { UsageLog } from '../data/schema'
import type { LogOtherData } from '../types'

export type CacheMetricsMode =
  | 'declared'
  | 'additive'
  | 'total_write'
  | 'total_read'
  | 'split'

export type CacheMetrics = {
  read: number
  write: number
  prompt?: number
  output: number
  parts: Array<[string, number]>
  total?: number
  plain?: number
  rate?: number
  mode?: CacheMetricsMode
}

type UnknownRecord = Record<string, unknown>

function asRecord(value: unknown): UnknownRecord | null {
  if (value === null || typeof value !== 'object' || Array.isArray(value)) {
    return null
  }
  return value as UnknownRecord
}

function parseCount(value: unknown): number {
  let candidate = value
  if (typeof candidate === 'string' && /^[0-9]+$/.test(candidate)) {
    candidate = Number(candidate)
  }
  return typeof candidate === 'number' &&
    Number.isSafeInteger(candidate) &&
    candidate >= 0
    ? candidate
    : Number.NaN
}

/**
 * Reads cache-related token counts from the same mix of fields used by
 * OpenAI / Claude / Gemini / NewAPI upstreams.
 */
export function getCacheMetrics(
  log: UsageLog,
  other: LogOtherData | null
): CacheMetrics {
  const meta = asRecord(other) ?? {}
  const logRecord = asRecord(log) ?? {}
  const nestedUsage = asRecord(meta.usage)
  const sources = [
    meta,
    nestedUsage,
    asRecord(meta.usage_facts),
    asRecord(meta.usageMetadata),
    asRecord(meta.usage_metadata),
    nestedUsage ? asRecord(nestedUsage.usageMetadata) : null,
    asRecord(logRecord.usage),
    logRecord,
  ].filter((value): value is UnknownRecord => value !== null)

  const field = (...keys: string[]): number | null => {
    for (const source of sources) {
      for (const key of keys) {
        const [head, nested] = key.split('.')
        const value = nested
          ? asRecord(source[head])?.[nested]
          : source[key]
        if (value !== undefined && value !== null) {
          return parseCount(value)
        }
      }
    }
    return null
  }

  const read = field(
    'cache_tokens',
    'cache_read_input_tokens',
    'cache_read_tokens',
    'prompt_tokens_details.cached_tokens',
    'input_tokens_details.cached_tokens',
    'cached_tokens',
    'cachedContentTokenCount',
    'cached_content_token_count',
    'prompt_cache_hit_tokens'
  )
  const declared = field(
    'input_tokens_total',
    'total_input_tokens',
    'promptTokenCount',
    'prompt_token_count'
  )
  const rawPrompt = field('input_tokens', 'prompt_tokens') ?? declared
  const logPrompt = parseCount(logRecord.prompt_tokens)
  const prompt =
    !Number.isFinite(logPrompt) ||
    (logPrompt === 0 && rawPrompt !== null && rawPrompt > 0)
      ? rawPrompt
      : logPrompt
  const writes = field('cache_creation_tokens', 'cache_creation_input_tokens')
  const writeAlias = field('cache_write_tokens', 'cache_write_input_tokens')
  const parts = (['5m', '30m', '1h', '12h'] as const)
    .map((period) => {
      const value = field(
        `cache_creation_tokens_${period}`,
        `cache_write_tokens_${period}`,
        `cache_creation.ephemeral_${period}_input_tokens`,
        `cache_creation_input_tokens_${period}`
      )
      return [period, value ?? 0] as [string, number]
    })
    .filter(([, value]) => value > 0)
  const split = parts.reduce((sum, [, value]) => sum + value, 0)
  const write = Math.max(writes ?? 0, writeAlias ?? 0, split)
  const hit = read ?? 0
  const outputValue = parseCount(
    logRecord.completion_tokens ??
      field('output_tokens', 'completion_tokens', 'candidatesTokenCount') ??
      0
  )

  const result: CacheMetrics = {
    read: hit,
    write,
    prompt: prompt ?? declared ?? undefined,
    output: Number.isFinite(outputValue) ? outputValue : 0,
    parts,
  }

  if (
    log.type !== 2 ||
    meta.violation_fee ||
    meta.violation_fee_code ||
    meta.violation_fee_marker ||
    meta.source === 'nyam-risk-fee-v1' ||
    (read === null && !(write > 0))
  ) {
    return result
  }

  const semantic = String(
    meta.usage_semantic ??
      asRecord(meta.usage)?.usage_semantic ??
      asRecord(meta.usage_facts)?.usage_semantic ??
      ''
  ).toLowerCase()
  const adminInfo = asRecord(meta.admin_info)
  const path = String(adminInfo?.usage_billing_path ?? '')
  const additive = ['anthropic', 'claude', 'additive'].includes(semantic)
  const inclusive = ['openai', 'gemini', 'total', 'inclusive'].includes(semantic)
  const rawSeparate =
    field(
      'cache_read_input_tokens',
      'cache_creation_input_tokens',
      'cache_creation.ephemeral_5m_input_tokens',
      'cache_creation.ephemeral_1h_input_tokens'
    ) !== null
  const rawTotal =
    field(
      'prompt_tokens_details.cached_tokens',
      'input_tokens_details.cached_tokens',
      'cachedContentTokenCount',
      'cached_content_token_count',
      'prompt_cache_hit_tokens'
    ) !== null
  const nativeSeparate = /^billing-usage-anthropic(?:-|$)/.test(path)
  const nativeTotal = /^billing-usage-(openai|gemini)(?:-|$)/.test(path)
  const separate =
    additive ||
    (!semantic &&
      (nativeSeparate || (!nativeTotal && !rawTotal && rawSeparate)))
  const miss = field('prompt_cache_miss_tokens')

  let total: number | null = null
  let mode: CacheMetricsMode | undefined
  if (declared !== null) {
    total = declared
    mode = 'declared'
  } else if (semantic && !additive && !inclusive) {
    return result
  } else if (separate && prompt !== null) {
    total = prompt + hit + write
    mode = 'additive'
  } else if (prompt !== null && !(prompt === 0 && miss !== null && miss > 0)) {
    total = prompt
    mode = write > 0 ? 'total_write' : 'total_read'
  } else if (miss !== null && write === 0) {
    total = hit + miss
    mode = 'split'
  } else {
    return result
  }

  if (
    total === null ||
    !Number.isSafeInteger(total) ||
    !Number.isSafeInteger(hit) ||
    !Number.isSafeInteger(write) ||
    !Number.isSafeInteger(hit + write) ||
    total <= 0 ||
    hit + write > total ||
    (read === null && write !== total)
  ) {
    return result
  }

  return {
    ...result,
    prompt: prompt ?? total,
    total,
    plain: total - hit - write,
    rate: hit / total,
    mode,
  }
}

export function formatCachePercent(rate: number, digits = 2): string {
  const percentage = rate * 100
  const rounded = Number(percentage.toFixed(digits))
  if (rate > 0 && rounded === 0) {
    return `<${(10 ** -digits).toFixed(digits)}%`
  }
  if (rate < 1 && rounded === 100) {
    return `>${(100 - 10 ** -digits).toFixed(digits)}%`
  }
  return `${rounded}%`
}

const CACHE_COLOR_STOPS: Array<[number, number, number, number]> = [
  [0, 187, 33, 55],
  [43, 226, 57, 61],
  [58, 243, 77, 49],
  [60, 244, 115, 29],
  [71, 242, 145, 16],
  [78, 234, 162, 17],
  [79.2, 215, 179, 37],
  [80, 153, 214, 91],
  [85, 116, 207, 104],
  [90, 69, 184, 111],
  [95, 26, 150, 87],
  [100, 5, 106, 65],
]

export function getCacheBarColor(rate: number): string {
  const percentage = rate * 100
  const index = CACHE_COLOR_STOPS.findIndex(([stop]) => percentage <= stop)
  const toIndex = index === -1 ? CACHE_COLOR_STOPS.length - 1 : index
  const to = CACHE_COLOR_STOPS[toIndex]
  const from = CACHE_COLOR_STOPS[Math.max(0, toIndex - 1)]
  const factor = toIndex
    ? (percentage - from[0]) / (to[0] - from[0])
    : 0
  const channels = [1, 2, 3].map((channel) =>
    Math.round(from[channel] + (to[channel] - from[channel]) * factor)
  )
  return `rgb(${channels.join(', ')})`
}
