import { describe, expect, test } from 'vitest'

import type { UsageLog } from '../../data/schema'
import type { LogOtherData } from '../../types'
import {
  formatCachePercent,
  getCacheBarColor,
  getCacheMetrics,
} from '../cache-metrics'

function makeLog(overrides: Partial<UsageLog> = {}): UsageLog {
  return {
    id: 1,
    user_id: 1,
    created_at: 1,
    type: 2,
    content: '',
    username: 'user',
    token_name: 'token',
    model_name: 'gpt-6.3-astra',
    quota: 0,
    prompt_tokens: 5417,
    completion_tokens: 354,
    use_time: 22,
    is_stream: true,
    channel: 1,
    channel_name: '',
    token_id: 1,
    group: 'GPT-鸡蛋',
    ip: '',
    other: '',
    request_id: '',
    upstream_request_id: '',
    ...overrides,
  }
}

describe('cache metrics', () => {
  test('computes total-input cache hit rate and plain input', () => {
    const metrics = getCacheMetrics(makeLog(), { cache_tokens: 4736 })
    expect(metrics.read).toBe(4736)
    expect(metrics.write).toBe(0)
    expect(metrics.prompt).toBe(5417)
    expect(metrics.total).toBe(5417)
    expect(metrics.plain).toBe(681)
    expect(metrics.mode).toBe('total_read')
    expect(metrics.rate).toBeCloseTo(4736 / 5417, 12)
    expect(formatCachePercent(metrics.rate ?? 0, 2)).toBe('87.43%')
    expect(formatCachePercent(metrics.rate ?? 0, 6)).toBe('87.428466%')
  })

  test('keeps zero cache hit rate valid so the bar renders 0%', () => {
    const metrics = getCacheMetrics(makeLog({ prompt_tokens: 100 }), {
      cache_tokens: 0,
    })
    expect(metrics.rate).toBe(0)
    expect(formatCachePercent(0, 2)).toBe('0%')
    expect(getCacheBarColor(0)).toBe('rgb(187, 33, 55)')
  })

  test('supports additive cache read/write semantics', () => {
    const metrics = getCacheMetrics(
      makeLog({ prompt_tokens: 100, completion_tokens: 20 }),
      {
        usage_semantic: 'anthropic',
        cache_read_input_tokens: 50,
        cache_creation_input_tokens: 20,
      } as unknown as LogOtherData
    )
    expect(metrics.total).toBe(170)
    expect(metrics.plain).toBe(100)
    expect(metrics.mode).toBe('additive')
    expect(metrics.rate).toBeCloseTo(50 / 170, 12)
  })

  test('ignores invalid cache counts that exceed total input', () => {
    const metrics = getCacheMetrics(makeLog({ prompt_tokens: 100 }), {
      cache_tokens: 120,
    })
    expect(metrics.rate).toBeUndefined()
    expect(metrics.mode).toBeUndefined()
  })

  test('formats tiny and near-full percentages with bounds', () => {
    expect(formatCachePercent(0.00001, 2)).toBe('<0.01%')
    expect(formatCachePercent(0.99999, 2)).toBe('>99.99%')
    expect(getCacheBarColor(1)).toBe('rgb(5, 106, 65)')
  })
})
