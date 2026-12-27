import { kinds, type Kind } from '@/api/workbench'

export const types = ['input', ...kinds] as const
export type NodeKind = Kind | 'input'
export interface CanvasNode {
  id: string
  kind: NodeKind
  prompt: string
  x: number
  y: number
  jobId?: string
}
export interface Edge { from: string; to: string }
export interface Graph { name: string; nodes: CanvasNode[]; edges: Edge[] }
export const maxNodes = 32
export const nodeWidth = 266
export const nodeHeight = 248
export const position = (index: number) => ({ x: 25 + index % 4 * 310, y: 28 + Math.floor(index / 4) * 286 })

export function canConnect(graph: Graph, from: string, to: string) {
  const source = graph.nodes.find(node => node.id === from)
  const target = graph.nodes.find(node => node.id === to)
  if (!source || !target || target.kind === 'input' || source.kind === 'audio' ||
    source.kind === 'image' && !['image', 'video'].includes(target.kind) ||
    source.kind === 'video' && target.kind !== 'audio' ||
    graph.edges.some(edge => edge.from === from && edge.to === to)) return false
  const pending = [to]
  const visited = new Set<string>()
  while (pending.length) {
    const id = pending.pop()!
    if (id === from) return false
    if (visited.has(id)) continue
    visited.add(id)
    graph.edges.forEach(edge => { if (edge.from === id) pending.push(edge.to) })
  }
  return true
}

function validId(value: unknown): value is string {
  return typeof value === 'string' && /^[a-zA-Z0-9_-]{1,128}$/.test(value)
}

// Cloud drafts and imported files are both untrusted. Reconstruct a bounded
// graph without evaluating paths or carrying through arbitrary extra keys.
export function parseGraph(raw: unknown): Graph | null {
  const data = raw as Partial<Graph>
  if (typeof data?.name !== 'string' || data.name.length > 100 ||
    !Array.isArray(data.nodes) || data.nodes.length > maxNodes ||
    !Array.isArray(data.edges) || data.edges.length > maxNodes * maxNodes) return null
  const graph: Graph = { name: data.name, nodes: [], edges: [] }
  for (const item of data.nodes) {
    if (!validId(item?.id) || graph.nodes.some(n => n.id === item.id) || !types.includes(item.kind) ||
      !Number.isFinite(item.x) || !Number.isFinite(item.y) || item.x < 0 || item.y < 0 || item.x > 8000 || item.y > 8000 ||
      typeof item.prompt !== 'string' || item.jobId !== undefined && !validId(item.jobId)) return null
    graph.nodes.push({ id: item.id, x: item.x, y: item.y, kind: item.kind, prompt: item.prompt, jobId: item.jobId })
  }
  for (const edge of data.edges) {
    if (!edge || !canConnect(graph, edge.from, edge.to)) return null
    graph.edges.push({ from: edge.from, to: edge.to })
  }
  return graph
}
