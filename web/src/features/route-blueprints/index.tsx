import { useEffect, useMemo, useRef, useState } from 'react'

import { api } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'

type Point = { x: number; y: number }
type Branch = { handle?: string; field?: string; operator?: string; value?: string; weight?: number }
type RouteNode = {
  id: string
  type: string
  name?: string
  position?: Point
  channel_id?: number
  first_token_timeout_ms?: number
  billing_multiplier?: number | null
  prompt?: string
  failure_types?: string[]
  branches?: Branch[]
}
type RouteEdge = { id?: string; from: string; to: string; from_output?: string; weight?: number }
type RouteConfig = { version: number; nodes: RouteNode[]; edges: RouteEdge[] }
type BlueprintView = { group: string; name: string; enabled: boolean; has_blueprint: boolean; config?: RouteConfig; updated_at?: number }
type ChannelBillingRule = { field: string; operator: string; value: string; multiplier: number }
type ChannelBilling = {
  channel_id: number
  channel_name: string
  status: number
  models: string
  billing_multiplier?: number | null
  billing_multiplier_rules?: ChannelBillingRule[]
}

const NODE_LABELS: Record<string, string> = {
  group_request: '分组请求入口',
  stream_decision: '流式判断',
  channel_call: '渠道调用',
  failure_decision: '失败判断',
  insert_prompt: '插入提示词',
  weighted_split: '加权分流',
  condition_router: '条件路由',
  return_result: '返回结果',
}
const NODE_OPTIONS = ['group_request', 'stream_decision', 'channel_call', 'failure_decision', 'insert_prompt', 'weighted_split', 'condition_router', 'return_result']
const OUTPUT_OPTIONS: Record<string, string[]> = {
  group_request: ['out'],
  insert_prompt: ['out'],
  stream_decision: ['stream', 'non_stream'],
  channel_call: ['success', 'failure'],
  failure_decision: ['match', 'otherwise'],
  condition_router: ['otherwise'],
  weighted_split: ['out'],
  return_result: [],
}
const OPERATOR_OPTIONS = [
  ['eq', '等于'], ['ne', '不等于'], ['contains', '包含'], ['not_contains', '不包含'],
  ['starts_with', '前缀'], ['ends_with', '后缀'], ['regex', '正则'], ['in', '在列表中'],
  ['not_in', '不在列表中'], ['gt', '大于'], ['gte', '大于等于'], ['lt', '小于'],
  ['lte', '小于等于'], ['exists', '存在'], ['not_exists', '不存在'],
]
const FAILURE_OPTIONS = [
  ['retryable_failure', '可重试失败'], ['rate_limited', '限流'], ['timeout', '超时'],
  ['upstream_server_error', '上游服务器错误'], ['all', '所有失败'],
]
const inputCls = 'h-8 w-full rounded-md border bg-background px-2 text-xs outline-none focus:ring-2 focus:ring-ring'
const btnCls = 'inline-flex h-8 items-center justify-center rounded-md border px-3 text-xs font-medium hover:bg-muted disabled:opacity-50'

function newId(prefix: string) {
  return `${prefix}-${Math.random().toString(36).slice(2, 8)}`
}
function defaultConfig(channelId?: number): RouteConfig {
  return {
    version: 1,
    nodes: [
      { id: 'start', type: 'group_request', name: '分组请求入口', position: { x: 40, y: 130 } },
      { id: 'channel-1', type: 'channel_call', name: '渠道调用', position: { x: 330, y: 130 }, channel_id: channelId || 0 },
      { id: 'return-1', type: 'return_result', name: '返回结果', position: { x: 640, y: 130 } },
    ],
    edges: [
      { id: 'edge-start', from: 'start', to: 'channel-1', from_output: 'out' },
      { id: 'edge-success', from: 'channel-1', to: 'return-1', from_output: 'success' },
      { id: 'edge-failure', from: 'channel-1', to: 'return-1', from_output: 'failure' },
    ],
  }
}
function cloneConfig(cfg: RouteConfig): RouteConfig { return JSON.parse(JSON.stringify(cfg)) as RouteConfig }
function nodeOutputs(node: RouteNode): string[] {
  if (node.type === 'condition_router') {
    return [...(node.branches || []).map((b, i) => b.handle || `branch_${i}`), 'otherwise']
  }
  return OUTPUT_OPTIONS[node.type] || []
}
function normalizeConfigPositions(cfg: RouteConfig) {
  cfg.nodes.forEach((node, index) => {
    if (!node.position) node.position = { x: 60 + (index % 3) * 260, y: 60 + Math.floor(index / 3) * 150 }
  })
}

function RouteBlueprintEditor() {
  const [groups, setGroups] = useState<string[]>([])
  const [blueprints, setBlueprints] = useState<BlueprintView[]>([])
  const [channels, setChannels] = useState<ChannelBilling[]>([])
  const [selectedGroup, setSelectedGroup] = useState('')
  const [selectedNodeId, setSelectedNodeId] = useState('')
  const [config, setConfig] = useState<RouteConfig | null>(null)
  const [enabled, setEnabled] = useState(false)
  const [hasBlueprint, setHasBlueprint] = useState(false)
  const [loading, setLoading] = useState(false)
  const [message, setMessage] = useState('')
  const [errors, setErrors] = useState<string[]>([])
  const [showImport, setShowImport] = useState(false)
  const [importText, setImportText] = useState('')
  const [channelBillingId, setChannelBillingId] = useState<number>(0)
  const [channelMultiplier, setChannelMultiplier] = useState('')
  const [channelRules, setChannelRules] = useState<ChannelBillingRule[]>([])
  const canvasRef = useRef<HTMLDivElement | null>(null)
  const dragRef = useRef<{ nodeId: string; startX: number; startY: number; originX: number; originY: number } | null>(null)

  const selectedNode = useMemo(() => config?.nodes.find((n) => n.id === selectedNodeId) || null, [config, selectedNodeId])
  const selectedBilling = useMemo(() => channels.find((c) => c.channel_id === channelBillingId) || null, [channels, channelBillingId])

  function syncChannelEditor(ch: ChannelBilling) {
    setChannelBillingId(ch.channel_id)
    setChannelMultiplier(ch.billing_multiplier == null ? '' : String(ch.billing_multiplier))
    setChannelRules((ch.billing_multiplier_rules || []).map((r) => ({ ...r })))
  }
  function loadGroupConfig(group: string, bpList: BlueprintView[], chList: ChannelBilling[]) {
    if (!group) return
    const found = bpList.find((b) => b.group === group)
    setSelectedNodeId('')
    setErrors([])
    if (found?.has_blueprint && found.config) {
      const cfg = cloneConfig(found.config)
      normalizeConfigPositions(cfg)
      setConfig(cfg)
      setEnabled(found.enabled)
      setHasBlueprint(true)
    } else {
      setConfig(defaultConfig(chList[0]?.channel_id))
      setEnabled(false)
      setHasBlueprint(false)
    }
  }
  async function loadAll(keepGroup?: string) {
    setLoading(true)
    try {
      const [bpRes, billingRes] = await Promise.all([
        api.get('/api/route_blueprint'),
        api.get('/api/route_blueprint/channel_billing'),
      ])
      const bpData = requireServerSuccess(bpRes.data).data as { groups: string[]; blueprints: BlueprintView[] }
      const billing = requireServerSuccess(billingRes.data).data as ChannelBilling[]
      setGroups(bpData.groups || [])
      setBlueprints(bpData.blueprints || [])
      setChannels(billing || [])
      if (billing?.length) {
        if (!channelBillingId) setChannelBillingId(billing[0].channel_id)
        syncChannelEditor(billing.find((c) => c.channel_id === (channelBillingId || billing[0].channel_id)) || billing[0])
      }
      const nextGroup = keepGroup || selectedGroup || bpData.groups?.[0] || ''
      setSelectedGroup(nextGroup)
      loadGroupConfig(nextGroup, bpData.blueprints || [], billing || [])
    } catch (err) {
      setMessage(err instanceof Error ? err.message : '加载失败')
    } finally {
      setLoading(false)
    }
  }
  useEffect(() => {
    loadAll()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  useEffect(() => {
    if (!config) return
    const onMove = (ev: PointerEvent) => {
      const drag = dragRef.current
      if (!drag) return
      setConfig((prev) => prev ? {
        ...prev,
        nodes: prev.nodes.map((node) => node.id === drag.nodeId ? {
          ...node,
          position: { x: Math.max(0, drag.originX + ev.clientX - drag.startX), y: Math.max(0, drag.originY + ev.clientY - drag.startY) },
        } : node),
      } : prev)
    }
    const onUp = () => { dragRef.current = null }
    window.addEventListener('pointermove', onMove)
    window.addEventListener('pointerup', onUp)
    return () => {
      window.removeEventListener('pointermove', onMove)
      window.removeEventListener('pointerup', onUp)
    }
  }, [config != null])

  function updateNode(id: string, patch: Partial<RouteNode>) {
    setConfig((prev) => prev ? { ...prev, nodes: prev.nodes.map((n) => n.id === id ? { ...n, ...patch } : n) } : prev)
  }
  function addNode(type: string) {
    if (!config) return
    const id = newId(type)
    const index = config.nodes.length
    const node: RouteNode = { id, type, name: NODE_LABELS[type] || type, position: { x: 60 + (index % 3) * 240, y: 60 + Math.floor(index / 3) * 140 } }
    if (type === 'channel_call') node.channel_id = channels[0]?.channel_id || 0
    if (type === 'failure_decision') node.failure_types = ['retryable_failure', 'rate_limited', 'timeout', 'upstream_server_error']
    if (type === 'condition_router') node.branches = [{ handle: 'branch_0', field: 'model', operator: 'eq', value: '' }]
    setConfig({ ...config, nodes: [...config.nodes, node] })
    setSelectedNodeId(id)
  }
  function duplicateNode(node: RouteNode) {
    if (!config) return
    const copy: RouteNode = {
      ...JSON.parse(JSON.stringify(node)),
      id: newId(node.type),
      name: `${node.name || NODE_LABELS[node.type] || node.type} 副本`,
      position: { x: (node.position?.x || 0) + 40, y: (node.position?.y || 0) + 50 },
    }
    setConfig({ ...config, nodes: [...config.nodes, copy] })
    setSelectedNodeId(copy.id)
  }
  function deleteNode(id: string) {
    if (!config) return
    if (config.nodes.filter((n) => n.type === 'group_request').length <= 1 && config.nodes.find((n) => n.id === id)?.type === 'group_request') {
      setMessage('分组请求入口节点不能删除')
      return
    }
    setConfig({ ...config, nodes: config.nodes.filter((n) => n.id !== id), edges: config.edges.filter((e) => e.from !== id && e.to !== id) })
    if (selectedNodeId === id) setSelectedNodeId('')
  }
  function updateBranch(index: number, patch: Partial<Branch>) {
    if (!selectedNode || !config) return
    const branches = [...(selectedNode.branches || [])]
    branches[index] = { ...branches[index], ...patch }
    const oldHandle = selectedNode.branches?.[index]?.handle
    setConfig({
      ...config,
      nodes: config.nodes.map((n) => n.id === selectedNode.id ? { ...n, branches } : n),
      edges: patch.handle && oldHandle && oldHandle !== patch.handle ? config.edges.map((e) => e.from === selectedNode.id && e.from_output === oldHandle ? { ...e, from_output: patch.handle } : e) : config.edges,
    })
  }
  function addBranch() {
    if (!selectedNode) return
    const branches = [...(selectedNode.branches || [])]
    branches.push({ handle: `branch_${branches.length}`, field: 'model', operator: 'eq', value: '' })
    updateNode(selectedNode.id, { branches })
  }
  function removeBranch(index: number) {
    if (!selectedNode || !config) return
    const removed = selectedNode.branches?.[index]
    const branches = [...(selectedNode.branches || [])].filter((_, i) => i !== index)
    setConfig({
      ...config,
      nodes: config.nodes.map((n) => n.id === selectedNode.id ? { ...n, branches } : n),
      edges: config.edges.filter((e) => !(e.from === selectedNode.id && removed?.handle && e.from_output === removed.handle)),
    })
  }
  function toggleFailureType(value: string) {
    if (!selectedNode) return
    const existing = new Set(selectedNode.failure_types || [])
    if (existing.has(value)) existing.delete(value); else existing.add(value)
    updateNode(selectedNode.id, { failure_types: [...existing] })
  }
  function addEdge() {
    if (!selectedNode || !config) return
    const target = config.nodes.find((n) => n.id !== selectedNode.id)
    if (!target) return
    const outputs = nodeOutputs(selectedNode)
    const used = new Set(config.edges.filter((e) => e.from === selectedNode.id).map((e) => e.from_output || 'out'))
    const out = outputs.find((o) => !used.has(o)) || outputs[0] || 'out'
    setConfig({ ...config, edges: [...config.edges, { id: newId('edge'), from: selectedNode.id, to: target.id, from_output: out, weight: selectedNode.type === 'weighted_split' ? 1 : undefined }] })
  }
  function updateEdge(index: number, patch: Partial<RouteEdge>) {
    if (!config) return
    const edges = [...config.edges]
    edges[index] = { ...edges[index], ...patch }
    setConfig({ ...config, edges })
  }
  function removeEdge(index: number) {
    if (!config) return
    setConfig({ ...config, edges: config.edges.filter((_, i) => i !== index) })
  }

  async function validateBlueprint() {
    if (!config) return false
    setErrors([])
    try {
      const res = await api.post('/api/route_blueprint/validate', { config })
      const data = requireServerSuccess(res.data).data as { valid: boolean; errors?: string[] }
      setErrors(data.errors || [])
      setMessage(data.valid ? '蓝图校验通过' : '蓝图校验失败')
      return data.valid
    } catch (err) {
      setMessage(err instanceof Error ? err.message : '校验失败')
      return false
    }
  }
  async function saveBlueprint() {
    if (!config || !selectedGroup) return
    setErrors([])
    try {
      const res = await api.post('/api/route_blueprint', {
        group: selectedGroup,
        name: `${selectedGroup} 路由蓝图`,
        enabled,
        config,
      })
      const data = requireServerSuccess(res.data).data as BlueprintView
      setHasBlueprint(true)
      setMessage(`已保存分组 ${selectedGroup} 的蓝图`)
      const nextBp = blueprints.some((b) => b.group === selectedGroup)
        ? blueprints.map((b) => (b.group === selectedGroup ? data : b))
        : [...blueprints, data]
      setBlueprints(nextBp)
    } catch (err) {
      setMessage(err instanceof Error ? err.message : '保存失败')
    }
  }
  async function toggleBlueprint() {
    if (!selectedGroup || !hasBlueprint) {
      setMessage('请先保存蓝图')
      return
    }
    try {
      const res = await api.post('/api/route_blueprint/toggle', { group: selectedGroup, enabled: !enabled })
      const data = requireServerSuccess(res.data).data as BlueprintView
      setEnabled(data.enabled)
      setBlueprints((prev) => prev.map((b) => (b.group === selectedGroup ? data : b)))
      setMessage(data.enabled ? '蓝图已启用' : '已切回旧路由')
    } catch (err) {
      setMessage(err instanceof Error ? err.message : '操作失败')
    }
  }
  async function deleteBlueprint() {
    if (!selectedGroup || !hasBlueprint || !window.confirm(`确定删除分组 ${selectedGroup} 的蓝图吗？`)) return
    try {
      await api.delete('/api/route_blueprint', { params: { group: selectedGroup } })
      setHasBlueprint(false)
      setEnabled(false)
      setConfig(defaultConfig(channels[0]?.channel_id))
      setBlueprints((prev) => prev.map((b) => b.group === selectedGroup ? { ...b, has_blueprint: false, config: undefined, enabled: false } : b))
      setMessage('蓝图已删除')
    } catch (err) {
      setMessage(err instanceof Error ? err.message : '删除失败')
    }
  }
  function importJson() {
    try {
      const parsed = JSON.parse(importText) as RouteConfig
      if (!parsed || !Array.isArray(parsed.nodes) || !Array.isArray(parsed.edges)) {
        throw new Error('JSON 必须包含 nodes 和 edges 数组')
      }
      const cfg = { version: parsed.version || 1, nodes: parsed.nodes, edges: parsed.edges }
      normalizeConfigPositions(cfg)
      setConfig(cfg)
      setShowImport(false)
      setImportText('')
      setErrors([])
      setMessage('JSON 已导入到画布，请校验并保存')
    } catch (err) {
      setMessage(err instanceof Error ? err.message : 'JSON 解析失败')
    }
  }
  async function copyJson() {
    if (!config) return
    try {
      await navigator.clipboard.writeText(JSON.stringify(config, null, 2))
      setMessage('蓝图 JSON 已复制')
    } catch {
      setMessage('复制失败')
    }
  }
  function selectChannelBilling(id: number) {
    const ch = channels.find((c) => c.channel_id === id)
    if (ch) syncChannelEditor(ch)
  }
  async function saveChannelBilling() {
    if (!channelBillingId) return
    let multiplier: number | null = null
    if (channelMultiplier.trim() !== '') {
      multiplier = Number(channelMultiplier)
      if (!Number.isFinite(multiplier) || multiplier < 0) {
        setMessage('渠道倍率必须是非负数字')
        return
      }
    }
    try {
      const res = await api.post('/api/route_blueprint/channel_billing', {
        channel_id: channelBillingId,
        billing_multiplier: multiplier,
        billing_multiplier_rules: channelRules.map((r) => ({ ...r, multiplier: Number(r.multiplier) })),
      })
      const data = requireServerSuccess(res.data).data as ChannelBilling
      setChannels((prev) => prev.map((c) => c.channel_id === data.channel_id ? data : c))
      syncChannelEditor(data)
      setMessage('渠道计费倍率已保存')
    } catch (err) {
      setMessage(err instanceof Error ? err.message : '保存失败')
    }
  }

  const nodeById = useMemo(() => {
    const map = new Map<string, RouteNode>()
    config?.nodes.forEach((n) => map.set(n.id, n))
    return map
  }, [config])
  const canvasWidth = useMemo(() => config?.nodes.length ? Math.max(900, ...config.nodes.map((n) => (n.position?.x || 0) + 260)) : 900, [config])
  const canvasHeight = useMemo(() => config?.nodes.length ? Math.max(480, ...config.nodes.map((n) => (n.position?.y || 0) + 160)) : 480, [config])
  const selectedEdges = useMemo(() => {
    if (!config || !selectedNode) return []
    return config.edges.map((edge, index) => ({ edge, index })).filter(({ edge }) => edge.from === selectedNode.id)
  }, [config, selectedNode])

  return (
    <div className='flex w-full min-w-0 flex-col gap-4 p-2 sm:p-4'>
      <div className='flex w-full min-w-0 flex-col gap-3 lg:flex-row lg:items-center lg:justify-between'>
        <div className='min-w-0'>
          <h1 className='text-xl font-semibold'>路由蓝图</h1>
          <p className='text-muted-foreground text-xs'>
            按分组编排文本生成请求的渠道路由；每个成功渠道步骤按该步计费倍率计费。
          </p>
        </div>
        <div className='grid w-full grid-cols-2 gap-2 sm:flex sm:flex-wrap sm:items-center lg:w-auto'>
          <select
            className={inputCls + ' col-span-2 w-full sm:w-48'}
            value={selectedGroup}
            onChange={(e) => {
              const group = e.target.value
              setSelectedGroup(group)
              loadGroupConfig(group, blueprints, channels)
            }}
          >
            {groups.map((g) => <option key={g} value={g}>{g}</option>)}
          </select>
          <button className={btnCls + ' w-full sm:w-auto'} onClick={saveBlueprint} disabled={loading || !config}>保存蓝图</button>
          <button className={btnCls + ' w-full sm:w-auto'} onClick={validateBlueprint} disabled={!config}>校验蓝图</button>
          <button className={btnCls + ' w-full sm:w-auto'} onClick={toggleBlueprint} disabled={!hasBlueprint}>{enabled ? '切回旧路由' : '启用蓝图'}</button>
          <button className={btnCls + ' w-full sm:w-auto'} onClick={copyJson} disabled={!config}>复制 JSON</button>
          <button className={btnCls + ' w-full sm:w-auto'} onClick={() => setShowImport((v) => !v)}>导入 JSON</button>
          <button className={btnCls + ' w-full sm:w-auto'} onClick={deleteBlueprint} disabled={!hasBlueprint}>删除蓝图</button>
        </div>
      </div>

      <div className='flex flex-wrap items-center gap-2 text-xs sm:gap-3'>
        <span className={'rounded-full px-2 py-1 ' + (enabled ? 'bg-green-500/15 text-green-700 dark:text-green-300' : 'bg-muted text-muted-foreground')}>
          {enabled ? '蓝图启用中' : '旧路由'}
        </span>
        {hasBlueprint && <span className='text-muted-foreground'>蓝图已保存</span>}
        {config && <span className='text-muted-foreground'>{config.nodes.length} 个节点 · {config.edges.length} 条连线</span>}
        {message && <span className='text-blue-600 dark:text-blue-300'>{message}</span>}
      </div>

      {showImport && (
        <div className='rounded-lg border p-3'>
          <div className='mb-2 text-xs font-medium'>粘贴蓝图 JSON 或打开 JSON 内容</div>
          <textarea
            className='min-h-40 w-full rounded-md border bg-background p-2 font-mono text-xs'
            value={importText}
            onChange={(e) => setImportText(e.target.value)}
            placeholder='{"version":1,"nodes":[],"edges":[]}'
          />
          <div className='mt-2 grid grid-cols-2 gap-2 sm:flex'>
            <button className={btnCls + ' w-full sm:w-auto'} onClick={importJson}>导入</button>
            <button className={btnCls + ' w-full sm:w-auto'} onClick={() => setShowImport(false)}>取消</button>
          </div>
        </div>
      )}

      {errors.length > 0 && (
        <div className='rounded-lg border border-red-300 bg-red-50 p-3 text-xs text-red-700 dark:border-red-900 dark:bg-red-950/40 dark:text-red-300'>
          <div className='mb-1 font-semibold'>校验错误</div>
          <ul className='list-disc space-y-0.5 pl-5'>
            {errors.map((e, i) => <li key={i}>{e}</li>)}
          </ul>
        </div>
      )}

      <div className='flex w-full min-w-0 flex-col gap-3 lg:flex-row lg:items-start'>
        <div className='w-full min-w-0 rounded-lg border p-2 lg:w-36 lg:shrink-0'>
          <div className='mb-2 text-xs font-semibold'>添加节点</div>
          <div className='grid grid-cols-2 gap-1 sm:grid-cols-4 lg:grid-cols-1'>
          {NODE_OPTIONS.map((type) => (
            <button key={type} className={btnCls + ' w-full justify-center px-2 lg:justify-start'} onClick={() => addNode(type)} disabled={!config}>
              {NODE_LABELS[type]}
            </button>
          ))}
          </div>
        </div>

        <div className='max-h-[60vh] w-full min-w-0 overflow-auto rounded-lg border bg-muted/20 lg:max-h-none lg:flex-1'>
          <div ref={canvasRef} className='relative' style={{ width: canvasWidth, height: canvasHeight, touchAction: 'pan-x pan-y' }} onContextMenu={(e) => e.preventDefault()}>
            <svg className='pointer-events-none absolute inset-0 h-full w-full'>
              {config?.edges.map((edge, idx) => {
                const from = nodeById.get(edge.from)
                const to = nodeById.get(edge.to)
                if (!from || !to) return null
                const x1 = (from.position?.x || 0) + 200
                const y1 = (from.position?.y || 0) + 36
                const x2 = to.position?.x || 0
                const y2 = (to.position?.y || 0) + 36
                return (
                  <g key={edge.id || idx}>
                    <line x1={x1} y1={y1} x2={x2} y2={y2} stroke='#94a3b8' strokeWidth='1.5' />
                    <text x={(x1 + x2) / 2} y={(y1 + y2) / 2 - 4} textAnchor='middle' fontSize='10' fill='#64748b'>
                      {edge.from_output || 'out'}{edge.weight ? ` (${edge.weight})` : ''}
                    </text>
                  </g>
                )
              })}
            </svg>
            {config?.nodes.map((node) => {
              const pos = node.position || { x: 0, y: 0 }
              return (
                <div
                  key={node.id}
                  className={'absolute w-[200px] cursor-move rounded-lg border bg-background p-2 shadow-sm select-none ' + (node.id === selectedNodeId ? 'border-blue-500 ring-2 ring-blue-500/20' : '')}
                  style={{ left: pos.x, top: pos.y, touchAction: 'none' }}
                  onPointerDown={(e) => {
                    if ((e.target as HTMLElement).tagName === 'BUTTON') return
                    setSelectedNodeId(node.id)
                    dragRef.current = { nodeId: node.id, startX: e.clientX, startY: e.clientY, originX: pos.x, originY: pos.y }
                  }}
                  onClick={() => setSelectedNodeId(node.id)}
                >
                  <div className='flex items-center justify-between gap-1'>
                    <span className='truncate text-xs font-semibold'>{node.name || NODE_LABELS[node.type] || node.type}</span>
                    <span className='bg-muted text-muted-foreground shrink-0 rounded px-1 py-0.5 text-[10px]'>{NODE_LABELS[node.type] || node.type}</span>
                  </div>
                  <div className='text-muted-foreground mt-1 truncate font-mono text-[10px]'>id: {node.id}</div>
                  {node.type === 'channel_call' && (
                    <div className='text-muted-foreground mt-1 truncate text-[10px]'>
                      渠道 #{node.channel_id || '-'}
                      {node.billing_multiplier != null ? ` · 倍率 ${node.billing_multiplier}` : ' · 继承分组倍率'}
                    </div>
                  )}
                  {node.type === 'insert_prompt' && <div className='text-muted-foreground mt-1 line-clamp-1 text-[10px]'>{node.prompt || '未填写提示词'}</div>}
                  {node.type === 'failure_decision' && <div className='text-muted-foreground mt-1 line-clamp-1 text-[10px]'>{(node.failure_types || []).join(', ') || '任意可重试失败'}</div>}
                  {node.type === 'condition_router' && <div className='text-muted-foreground mt-1 text-[10px]'>{(node.branches || []).length} 个分支</div>}
                </div>
              )
            })}
          </div>
        </div>

        <div className='w-full min-w-0 space-y-3 rounded-lg border p-3 lg:w-80 lg:shrink-0'>
          {!selectedNode && <div className='text-muted-foreground text-xs'>选择画布中的节点可编辑节点设置、分支和连线。</div>}
          {selectedNode && config && (
            <>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <div className='text-sm font-semibold'>节点设置</div>
                <div className='flex shrink-0 gap-1'>
                  <button className={btnCls + ' h-7 px-2'} onClick={() => duplicateNode(selectedNode)}>复制</button>
                  <button className={btnCls + ' h-7 px-2'} onClick={() => deleteNode(selectedNode.id)}>删除</button>
                </div>
              </div>
              <label className='block text-xs'>
                <span className='text-muted-foreground'>节点名称</span>
                <input className={inputCls + ' mt-1'} value={selectedNode.name || ''} onChange={(e) => updateNode(selectedNode.id, { name: e.target.value })} />
              </label>
              <div className='text-muted-foreground text-[11px]'>类型：{NODE_LABELS[selectedNode.type] || selectedNode.type} · ID：{selectedNode.id}</div>

              {selectedNode.type === 'channel_call' && (
                <div className='space-y-2 rounded-md border p-2'>
                  <label className='block text-xs'>
                    <span className='text-muted-foreground'>选择渠道</span>
                    <select className={inputCls + ' mt-1'} value={selectedNode.channel_id || 0} onChange={(e) => updateNode(selectedNode.id, { channel_id: Number(e.target.value) })}>
                      <option value={0}>请选择渠道</option>
                      {channels.map((ch) => <option key={ch.channel_id} value={ch.channel_id}>#{ch.channel_id} {ch.channel_name}</option>)}
                    </select>
                  </label>
                  <label className='block text-xs'>
                    <span className='text-muted-foreground'>首 Token 超时 (ms，0 使用默认)</span>
                    <input type='number' min={0} className={inputCls + ' mt-1'} value={selectedNode.first_token_timeout_ms || 0} onChange={(e) => updateNode(selectedNode.id, { first_token_timeout_ms: Number(e.target.value) })} />
                  </label>
                  <label className='block text-xs'>
                    <span className='text-muted-foreground'>渠道计费倍率（留空继承分组倍率）</span>
                    <input
                      type='number' step='0.001' min={0} className={inputCls + ' mt-1'}
                      value={selectedNode.billing_multiplier == null ? '' : selectedNode.billing_multiplier}
                      placeholder='继承分组倍率'
                      onChange={(e) => {
                        const v = e.target.value
                        updateNode(selectedNode.id, { billing_multiplier: v.trim() === '' ? null : Number(v) })
                      }}
                    />
                  </label>
                  <p className='text-muted-foreground text-[11px]'>覆盖该步骤的分组倍率；每个成功渠道调用按该步实际倍率计费。</p>
                </div>
              )}

              {selectedNode.type === 'insert_prompt' && (
                <label className='block text-xs'>
                  <span className='text-muted-foreground'>系统提示词</span>
                  <textarea
                    className='mt-1 min-h-24 w-full rounded-md border bg-background p-2 text-xs'
                    value={selectedNode.prompt || ''}
                    onChange={(e) => updateNode(selectedNode.id, { prompt: e.target.value })}
                    placeholder='在下一次渠道调用前插入 system instruction'
                  />
                </label>
              )}

              {selectedNode.type === 'failure_decision' && (
                <div className='space-y-1.5 rounded-md border p-2'>
                  <div className='text-xs font-medium'>匹配的失败类型</div>
                  {FAILURE_OPTIONS.map(([value, label]) => (
                    <label key={value} className='flex items-center gap-2 text-xs'>
                      <input type='checkbox' checked={(selectedNode.failure_types || []).includes(value)} onChange={() => toggleFailureType(value)} />
                      {label} <span className='text-muted-foreground font-mono text-[10px]'>{value}</span>
                    </label>
                  ))}
                  <p className='text-muted-foreground text-[11px]'>匹配后走 match 分支，否则走 otherwise 分支。</p>
                </div>
              )}

              {selectedNode.type === 'condition_router' && (
                <div className='space-y-2 rounded-md border p-2'>
                  <div className='flex items-center justify-between'>
                    <span className='text-xs font-medium'>条件分支</span>
                    <button className={btnCls + ' h-7 px-2'} onClick={addBranch}>添加分支</button>
                  </div>
                  <p className='text-muted-foreground text-[11px]'>
                    按顺序匹配第一条命中的分支，未命中走 otherwise。字段支持 model、stream、user_group、token_group、request_path、header.xxx、body.xxx。
                  </p>
                  {(selectedNode.branches || []).map((branch, index) => (
                    <div key={branch.handle || index} className='space-y-1 rounded border p-2'>
                      <div className='flex items-center justify-between gap-2'>
                        <input className={inputCls + ' h-7 min-w-0 flex-1'} value={branch.handle || `branch_${index}`} onChange={(e) => updateBranch(index, { handle: e.target.value })} />
                        <button className={btnCls + ' h-7 px-2'} onClick={() => removeBranch(index)}>移除</button>
                      </div>
                      <input className={inputCls + ' h-7'} value={branch.field || ''} placeholder='字段，例如 model' onChange={(e) => updateBranch(index, { field: e.target.value })} />
                      <select className={inputCls + ' h-7'} value={branch.operator || 'eq'} onChange={(e) => updateBranch(index, { operator: e.target.value })}>
                        {OPERATOR_OPTIONS.map(([op, label]) => <option key={op} value={op}>{label}</option>)}
                      </select>
                      <input className={inputCls + ' h-7'} value={branch.value || ''} placeholder='比较值' onChange={(e) => updateBranch(index, { value: e.target.value })} />
                    </div>
                  ))}
                </div>
              )}

              {selectedNode.type === 'weighted_split' && <p className='text-muted-foreground text-[11px]'>每个输出连接按权重随机选择一个分支；请在下方连线中调整权重。</p>}
              {selectedNode.type === 'stream_decision' && <p className='text-muted-foreground text-[11px]'>按原始请求是否流式选择 stream 或 non_stream 分支。</p>}
              {selectedNode.type === 'group_request' && <p className='text-muted-foreground text-[11px]'>分组请求从这里进入蓝图。</p>}
              {selectedNode.type === 'return_result' && <p className='text-muted-foreground text-[11px]'>将当前结果或失败返回给客户端；返回前需要连接一个渠道调用。</p>}

              <div className='space-y-2 rounded-md border p-2'>
                <div className='flex items-center justify-between'>
                  <span className='text-xs font-medium'>输出连线</span>
                  {selectedNode.type !== 'return_result' && <button className={btnCls + ' h-7 px-2'} onClick={addEdge}>添加连线</button>}
                </div>
                {selectedEdges.length === 0 && <div className='text-muted-foreground text-[11px]'>暂无连线</div>}
                {selectedEdges.map(({ edge, index }) => (
                  <div key={edge.id || index} className='space-y-1 rounded border p-2'>
                    <div className='flex items-center justify-between'>
                      <span className='text-muted-foreground text-[11px]'>连线 {index + 1}</span>
                      <button className={btnCls + ' h-6 px-2'} onClick={() => removeEdge(index)}>删除</button>
                    </div>
                    <select className={inputCls + ' h-7'} value={edge.from_output || 'out'} onChange={(e) => updateEdge(index, { from_output: e.target.value })}>
                      {nodeOutputs(selectedNode).map((out) => <option key={out} value={out}>{out}</option>)}
                    </select>
                    <select className={inputCls + ' h-7'} value={edge.to} onChange={(e) => updateEdge(index, { to: e.target.value })}>
                      {config.nodes.filter((n) => n.id !== selectedNode.id).map((n) => (
                        <option key={n.id} value={n.id}>{n.name || NODE_LABELS[n.type] || n.id} ({n.id})</option>
                      ))}
                    </select>
                    {selectedNode.type === 'weighted_split' && (
                      <input type='number' min={0} step='0.1' className={inputCls + ' h-7'} value={edge.weight ?? 1} onChange={(e) => updateEdge(index, { weight: Number(e.target.value) })} placeholder='权重' />
                    )}
                  </div>
                ))}
              </div>
            </>
          )}
        </div>
      </div>

      <div className='rounded-lg border p-3'>
        <div className='mb-2 flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between'>
          <div className='min-w-0'>
            <div className='text-sm font-semibold'>渠道计费倍率与规则倍率</div>
            <div className='text-muted-foreground text-xs'>第一条命中的规则设置该步骤倍率；未命中使用渠道倍率；未设置则继承分组倍率。</div>
          </div>
          <select className={inputCls + ' w-full sm:w-64'} value={channelBillingId} onChange={(e) => selectChannelBilling(Number(e.target.value))}>
            {channels.map((ch) => <option key={ch.channel_id} value={ch.channel_id}>#{ch.channel_id} {ch.channel_name}</option>)}
          </select>
        </div>
        {selectedBilling && (
          <div className='space-y-3'>
            <div className='grid grid-cols-1 items-end gap-2 sm:flex sm:flex-wrap sm:items-end sm:gap-3'>
              <label className='block min-w-0 text-xs'>
                <span className='text-muted-foreground'>渠道计费倍率（留空继承分组倍率）</span>
                <input type='number' step='0.001' min={0} className={inputCls + ' mt-1 w-full sm:w-48'} value={channelMultiplier} onChange={(e) => setChannelMultiplier(e.target.value)} placeholder='继承分组倍率' />
              </label>
              <button className={btnCls + ' w-full sm:w-auto'} onClick={() => setChannelRules((prev) => [...prev, { field: 'model', operator: 'eq', value: '', multiplier: 1 }])}>添加规则</button>
              <button className={btnCls + ' w-full sm:w-auto'} onClick={saveChannelBilling}>保存渠道计费设置</button>
            </div>
            {channelRules.map((rule, index) => (
              <div key={index} className='grid grid-cols-1 items-end gap-2 rounded border p-2 sm:flex sm:flex-wrap sm:items-end'>
                <label className='min-w-0 text-xs'>
                  <span className='text-muted-foreground'>字段</span>
                  <input className={inputCls + ' mt-1 w-full sm:w-44'} value={rule.field} onChange={(e) => setChannelRules((prev) => prev.map((r, i) => i === index ? { ...r, field: e.target.value } : r))} placeholder='model / stream / body.xxx' />
                </label>
                <label className='min-w-0 text-xs'>
                  <span className='text-muted-foreground'>比较符</span>
                  <select className={inputCls + ' mt-1 w-full sm:w-32'} value={rule.operator} onChange={(e) => setChannelRules((prev) => prev.map((r, i) => i === index ? { ...r, operator: e.target.value } : r))}>
                    {OPERATOR_OPTIONS.map(([op, label]) => <option key={op} value={op}>{label}</option>)}
                  </select>
                </label>
                <label className='min-w-0 text-xs'>
                  <span className='text-muted-foreground'>比较值</span>
                  <input className={inputCls + ' mt-1 w-full sm:w-44'} value={rule.value} onChange={(e) => setChannelRules((prev) => prev.map((r, i) => i === index ? { ...r, value: e.target.value } : r))} />
                </label>
                <label className='min-w-0 text-xs'>
                  <span className='text-muted-foreground'>倍率</span>
                  <input type='number' step='0.001' min={0} className={inputCls + ' mt-1 w-full sm:w-28'} value={rule.multiplier} onChange={(e) => setChannelRules((prev) => prev.map((r, i) => i === index ? { ...r, multiplier: Number(e.target.value) } : r))} />
                </label>
                <button className={btnCls + ' w-full sm:w-auto'} onClick={() => setChannelRules((prev) => prev.filter((_, i) => i !== index))}>删除</button>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  )
}

export function RouteBlueprints() {
  return <RouteBlueprintEditor />
}
