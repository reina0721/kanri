export const KANRI_NODE_PROTOCOL = 'kanri-node'

export interface NodeReference {
  spaceId: string
  nodeId: string
}

const safeId = /^[a-zA-Z0-9_-]+$/

export function buildKanriNodeUri(spaceId: string, nodeId: string): string {
  if (!safeId.test(spaceId) || !safeId.test(nodeId))
    throw new TypeError('Invalid node reference')
  return `${KANRI_NODE_PROTOCOL}://${spaceId}/${nodeId}`
}

export function parseKanriNodeUri(value?: string): NodeReference | null {
  if (!value?.startsWith(`${KANRI_NODE_PROTOCOL}://`)) return null
  const parts = value.slice(KANRI_NODE_PROTOCOL.length + 3).split('/')
  if (parts.length !== 2 || !parts.every((part) => safeId.test(part)))
    return null
  return { spaceId: parts[0], nodeId: parts[1] }
}
