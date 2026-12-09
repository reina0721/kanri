export type ConnectionDriver = 'postgres' | 'mongodb'

export interface HostPort {
  host: string
  port: string
}

export interface ConnectionFields {
  hosts: HostPort[]
  username: string
  database: string
  sslmode: string
  authSource: string
  replicaSet: string
}

interface ParsedConnection extends ConnectionFields {
  embeddedPassword?: string
}

export const emptyConnection: ConnectionFields = {
  hosts: [{ host: '', port: '' }],
  username: '',
  database: '',
  sslmode: '',
  authSource: '',
  replicaSet: '',
}

export const connectionTemplates = {
  postgres: 'postgresql://kanri@db.example.com:5432/kanri?sslmode=require',
  mongodb:
    'mongodb://db1.example.com:27017,db2.example.com:27017/?replicaSet=rs0',
}

export const postgresTlsModes = [
  'disable',
  'allow',
  'prefer',
  'require',
  'verify-ca',
  'verify-full',
]

function uriHost(host: string): string | null {
  if (/^[a-zA-Z0-9._-]+$/.test(host)) return host
  const address =
    host.startsWith('[') && host.endsWith(']') ? host.slice(1, -1) : host
  if (!address.includes(':') || !/^[a-fA-F0-9:.]+$/.test(address)) return null
  try {
    return new URL(`http://[${address}]`).hostname
  } catch {
    return null
  }
}

function formatHost(address: HostPort): string {
  const host = uriHost(address.host.trim())
  const port = address.port.trim()
  if (
    !host ||
    (port && (!/^\d+$/.test(port) || Number(port) < 1 || Number(port) > 65535))
  )
    return ''
  return port ? `${host}:${port}` : host
}

function parseHosts(authority: string): HostPort[] | null {
  const hosts: HostPort[] = []
  for (const address of authority.split(',')) {
    const match = /^(\[[\da-fA-F:.]+\]|[\w.-]+)(?::(\d+))?$/.exec(address)
    if (!match) return null
    const host = { host: match[1], port: match[2] ?? '' }
    if (!formatHost(host)) return null
    hosts.push(host)
  }
  return hosts
}

export function formatConnection(
  driver: ConnectionDriver,
  fields: ConnectionFields
): string {
  const hosts = fields.hosts.map(formatHost)
  if (hosts.length === 0 || hosts.some((host) => !host)) return ''
  const user =
    driver === 'postgres' && fields.username
      ? `${encodeURIComponent(fields.username)}@`
      : ''
  const path = driver === 'postgres' ? encodeURIComponent(fields.database) : ''
  const options = new URLSearchParams()
  if (driver === 'postgres' && fields.sslmode)
    options.set('sslmode', fields.sslmode)
  if (driver === 'mongodb') {
    if (fields.replicaSet) options.set('replicaSet', fields.replicaSet)
    if (fields.authSource) options.set('authSource', fields.authSource)
  }
  const query = options.toString()
  const scheme = driver === 'postgres' ? 'postgresql' : 'mongodb'
  return `${scheme}://${user}${hosts.join(',')}/${path}${query ? `?${query}` : ''}`
}

// Only convert the subset that every visual field can represent.
export function parseConnection(
  driver: ConnectionDriver,
  text: string,
  separateCredentials = false
): ParsedConnection | null {
  if (!text) return { ...emptyConnection }
  const match =
    /^(postgres(?:ql)?|mongodb):\/\/(?:(?<user>[^@:/?#]+)(?::(?<password>[^@:/?#]*))?@)?(?<authority>[^@/?#]+)(?:\/(?<path>[^/?#]*))?(?:\?(?<query>[^#]+))?$/.exec(
      text
    )
  if (
    !match ||
    (driver === 'postgres'
      ? !match[1].startsWith('postgres')
      : match[1] !== 'mongodb')
  )
    return null
  const { user, password, authority, path, query } = match.groups!
  const hosts = parseHosts(authority)
  if (!hosts || (driver === 'postgres' && hosts.length !== 1)) return null
  if (
    password === '' ||
    (driver === 'mongodb' && ((user && !password) || (path && !user)))
  )
    return null
  const fields: ParsedConnection = { ...emptyConnection, hosts }
  try {
    fields.username = decodeURIComponent(user ?? '')
    if (password) fields.embeddedPassword = decodeURIComponent(password)
    if (driver === 'postgres') fields.database = decodeURIComponent(path ?? '')
    if (query) {
      if (query.includes(';')) return null
      decodeURIComponent(query)
      for (const [key, value] of new URLSearchParams(query)) {
        if (
          driver === 'postgres' &&
          key === 'sslmode' &&
          postgresTlsModes.includes(value) &&
          !fields.sslmode
        ) {
          fields.sslmode = value
        } else if (
          driver === 'mongodb' &&
          (key === 'authSource' || key === 'replicaSet') &&
          value &&
          !fields[key]
        ) {
          fields[key] = value
        } else {
          return null
        }
      }
    }
    if (driver === 'mongodb' && path && !fields.authSource && !separateCredentials)
      fields.authSource = decodeURIComponent(path)
  } catch {
    return null
  }
  return fields
}

// Summaries are built from validated addresses and database names. Any URI option may carry credentials.
export function connectionSummary(
  raw: string,
  mongoDatabase?: unknown
): string | null {
  const uri =
    /^(postgres(?:ql)?|mongodb(?:\+srv)?):\/\/(?:[^@/?#]+@)?([^@/?#]+)(?:\/([^/?#]*))?(?:\?[^#]*)?$/i.exec(
      raw
    )
  if (!uri) return null
  const hosts = parseHosts(uri[2])
  if (!hosts) return null
  let database: string
  try {
    database = uri[1].toLowerCase().startsWith('mongodb')
      ? typeof mongoDatabase === 'string' && mongoDatabase
        ? mongoDatabase
        : 'kanri'
      : decodeURIComponent(uri[3] ?? '')
  } catch {
    return null
  }
  if (database && !/^[\p{L}\p{N}_. -]+$/u.test(database)) return null
  const label = hosts.map(formatHost).join(', ')
  return database ? `${label} / ${database}` : label
}
