import { useState } from 'react'
import { beforeEach, expect, it } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import i18n from '@/lib/i18n'
import { ConnectionEditor } from './connection-editor'
import {
  connectionSummary,
  formatConnection,
  parseConnection,
  type ConnectionDriver,
} from './connection-string'
import { DriverFieldsForm } from './driver-fields-form'

function Example({
  driver,
  initial = '',
}: {
  driver: ConnectionDriver
  initial?: string
}) {
  const [value, setValue] = useState(initial)
  return (
    <>
      <ConnectionEditor
        id='connection'
        driver={driver}
        value={value}
        onChange={setValue}
        disabled={false}
      />
      <output data-testid='payload'>{value}</output>
    </>
  )
}

beforeEach(async () => {
  await i18n.changeLanguage('en')
})

it('applies templates only on selection and encodes visual inputs for the request', async () => {
  const screen = await render(<Example driver='postgres' />)
  await expect.element(screen.getByTestId('payload')).toHaveTextContent(/^$/)
  await userEvent.click(screen.getByRole('button', { name: 'Use a template' }))
  await expect
    .element(screen.getByTestId('payload'))
    .toHaveTextContent(
      'postgresql://kanri@db.example.com:5432/kanri?sslmode=require'
    )
  await userEvent.fill(
    screen.getByLabelText('Username', { exact: true }),
    'alice+@/'
  )
  await userEvent.fill(
    screen.getByLabelText('Database', { exact: true }),
    'project/alpha'
  )
  await userEvent.fill(
    screen.getByLabelText('Host', { exact: true }),
    '2001:db8::1'
  )
  const expected =
    'postgresql://alice%2B%40%2F@[2001:db8::1]:5432/project%2Falpha?sslmode=require'
  await expect
    .element(screen.getByTestId('payload'))
    .toHaveTextContent(expected)
  await userEvent.click(
    screen.getByRole('button', { name: 'Connection string' })
  )
  await expect
    .element(screen.getByLabelText('DSN', { exact: true }))
    .toHaveValue(expected)
  await expect
    .element(screen.getByLabelText('DSN', { exact: true }))
    .toHaveAttribute('type', 'text')
  await userEvent.click(
    screen.getByRole('button', { name: 'Connection fields' })
  )
  await expect
    .element(screen.getByLabelText('Username', { exact: true }))
    .toHaveValue('alice+@/')
})

it('retains incomplete visual fields across a read-only visit to string mode', async () => {
  const screen = await render(<Example driver='postgres' />)
  await userEvent.fill(
    screen.getByLabelText('Database', { exact: true }),
    'draft'
  )
  await userEvent.fill(screen.getByLabelText('Port', { exact: true }), '70000')
  await userEvent.click(
    screen.getByRole('button', { name: 'Connection string' })
  )
  await userEvent.click(
    screen.getByRole('button', { name: 'Connection fields' })
  )
  await expect
    .element(screen.getByLabelText('Database', { exact: true }))
    .toHaveValue('draft')
  await expect
    .element(screen.getByLabelText('Port', { exact: true }))
    .toHaveValue('70000')
})

function DriverExample({
  driver,
  initial,
  stored = false,
}: {
  driver: ConnectionDriver
  initial: Record<string, string>
  stored?: boolean
}) {
  const [values, setValues] = useState<Record<string, unknown>>(initial)
  const key = driver === 'postgres' ? 'dsn' : 'uri'
  return (
    <>
      <DriverFieldsForm
        idPrefix='test'
        hasSecrets={{ password: stored }}
        driver={{
          driver,
          displayName: driver,
          kind: 'datastore',
          fields: [
            { key, type: 'string' },
            { key: 'password', type: 'secret' },
            ...(driver === 'mongodb'
              ? [{ key: 'username', type: 'string' as const }]
              : []),
          ],
        }}
        values={values}
        onChange={setValues}
      />
      <output data-testid='config'>{JSON.stringify(values)}</output>
    </>
  )
}

it('normalizes edited PostgreSQL identifiers for submission while keeping internal spaces editable', async () => {
  const password = '  p@ss:/%+  '
  const screen = await render(<DriverExample driver='postgres' initial={{
    dsn: 'postgres://original@db/old?sslmode=disable', password,
  }} />)
  const username = screen.getByLabelText('Username', { exact: true })
  const database = screen.getByLabelText('Database', { exact: true })
  const config = () => JSON.parse(screen.getByTestId('config').element().textContent!)

  await userEvent.fill(username, '  team member\u00a0')
  await expect.element(username).toHaveFocus()
  expect(config()).toEqual({ dsn: 'postgresql://team%20member@db/old?sslmode=disable', password })
  await userEvent.clear(database)
  await expect.element(username).toHaveValue('team member')
  await userEvent.type(database, '  my database  ')
  await expect.element(database).toHaveValue('  my database  ')
  const expected = 'postgresql://team%20member@db/my%20database?sslmode=disable'
  expect(config()).toEqual({ dsn: expected, password })
  await userEvent.click(screen.getByRole('button', { name: 'Connection string' }))
  await expect.element(screen.getByLabelText('DSN')).toHaveValue(expected)
  await userEvent.click(screen.getByRole('button', { name: 'Connection fields' }))
  await expect.element(database).toHaveValue('my database')
})

it('keeps explicitly encoded edge spaces on unrelated edits and normalizes a pasted replacement', async () => {
  const original = 'postgres://%20original%20@db/%20catalog%20?sslmode=disable'
  const screen = await render(<Example driver='postgres' initial={original} />)
  const username = screen.getByLabelText('Username', { exact: true })
  const database = screen.getByLabelText('Database', { exact: true })
  await userEvent.click(username)
  await userEvent.click(database)
  await userEvent.fill(screen.getByLabelText('Port'), '5433')
  await expect.element(username).toHaveValue(' original ')
  await expect.element(database).toHaveValue(' catalog ')
  await expect.element(screen.getByTestId('payload')).toHaveTextContent(
    'postgresql://%20original%20@db:5433/%20catalog%20?sslmode=disable'
  )

  await userEvent.click(username)
  const input = username.element() as HTMLInputElement
  input.select()
  const pasted = '\u00a0copied role  '
  input.setRangeText(pasted)
  input.dispatchEvent(new InputEvent('input', { bubbles: true, inputType: 'insertFromPaste', data: pasted }))
  await expect.element(screen.getByTestId('payload')).toHaveTextContent(
    'postgresql://copied%20role@db:5433/%20catalog%20?sslmode=disable'
  )
  await userEvent.tab()
  await expect.element(username).toHaveValue('copied role')
})

it('imports encoded Mongo credentials and the authentication database only on explicit conversion', async () => {
  const uri = 'mongodb://a%40b:p%2B%3F@db1,db2/accounts?replicaSet=one'
  const screen = await render(
    <DriverExample driver='mongodb' initial={{ uri, database: 'business' }} />
  )
  await expect.element(screen.getByLabelText('URI')).toHaveValue(uri)
  await expect
    .element(screen.getByLabelText('URI'))
    .toHaveAttribute('type', 'password')
  await expect
    .element(screen.getByLabelText('Password', { exact: true }))
    .toHaveValue('')
  await userEvent.click(
    screen.getByRole('button', { name: 'Connection fields' })
  )
  await expect
    .element(screen.getByLabelText('Password', { exact: true }))
    .toHaveValue('p+?')
  await expect
    .element(screen.getByLabelText('Username', { exact: true }))
    .toHaveValue('a@b')
  await expect
    .element(screen.getByLabelText('Authentication database'))
    .toHaveValue('accounts')
  await expect
    .element(screen.getByTestId('config'))
    .toHaveTextContent(
      '"uri":"mongodb://db1,db2/?replicaSet=one&authSource=accounts"'
    )
  await expect
    .element(screen.getByTestId('config'))
    .toHaveTextContent('"database":"business"')
})

it.each([true, false])(
  'retains the effective PostgreSQL password override (stored=%s)',
  async (stored) => {
    const initial = {
      dsn: 'postgres://alice:p%40ss@db/main',
      password: stored ? '' : 'override',
    }
    const screen = await render(
      <DriverExample driver='postgres' initial={initial} stored={stored} />
    )
    await userEvent.click(
      screen.getByRole('button', { name: 'Connection fields' })
    )
    await expect
      .element(screen.getByLabelText('Username', { exact: true }))
      .toHaveValue('alice')
    await expect
      .element(screen.getByLabelText('Password', { exact: true }))
      .toHaveValue(initial.password)
    await expect
      .element(screen.getByTestId('config'))
      .toHaveTextContent('"dsn":"postgresql://alice@db/main"')
  }
)

it('preserves advanced raw URIs and switches back when the input becomes representable', async () => {
  const original =
    'mongodb+srv://user:password@example.com/?retryWrites=true&authSource=app'
  const screen = await render(<Example driver='mongodb' initial={original} />)
  await expect
    .element(screen.getByLabelText('URI', { exact: true }))
    .toHaveValue(original)
  await expect
    .element(screen.getByRole('button', { name: 'Use a template' }))
    .not.toBeInTheDocument()
  await expect
    .element(screen.getByRole('button', { name: 'Connection fields' }))
    .toBeDisabled()
  await userEvent.fill(
    screen.getByLabelText('URI', { exact: true }),
    'mongodb://host:27017/?authSource=team%20one'
  )
  await userEvent.click(
    screen.getByRole('button', { name: 'Connection fields' })
  )
  await expect
    .element(screen.getByLabelText('Authentication database'))
    .toHaveValue('team one')
  await userEvent.fill(
    screen.getByLabelText('Replica set', { exact: true }),
    'rs+0'
  )
  await expect
    .element(screen.getByTestId('payload'))
    .toHaveTextContent(
      'mongodb://host:27017/?replicaSet=rs%2B0&authSource=team+one'
    )
})

it('edits a replica set one host at a time and retains per-host ports across modes', async () => {
  const screen = await render(<Example driver='mongodb' />)
  await userEvent.click(screen.getByRole('button', { name: 'Use a template' }))
  await expect
    .element(screen.getByTestId('payload'))
    .toHaveTextContent(
      'mongodb://db1.example.com:27017,db2.example.com:27017/?replicaSet=rs0'
    )
  await userEvent.fill(screen.getByLabelText('Port 2'), '27020')
  await userEvent.click(screen.getByRole('button', { name: 'Add host' }))
  await userEvent.fill(
    screen.getByLabelText('Host 3', { exact: true }),
    '2001:db8::3'
  )
  await userEvent.fill(screen.getByLabelText('Port 3'), '27030')
  await userEvent.click(screen.getByRole('button', { name: 'Remove host 1' }))
  await userEvent.click(
    screen.getByRole('button', { name: 'Connection string' })
  )
  await expect
    .element(screen.getByLabelText('URI'))
    .toHaveValue(
      'mongodb://db2.example.com:27020,[2001:db8::3]:27030/?replicaSet=rs0'
    )
  await userEvent.click(
    screen.getByRole('button', { name: 'Connection fields' })
  )
  await expect.element(screen.getByLabelText('Port 2')).toHaveValue('27030')
})

it('keeps unsupported input in raw mode and shows only network addresses in summaries', () => {
  for (const [driver, raw, summary] of [
    ['postgres', "host=db user=app password='long secret'", null],
    [
      'postgres',
      'postgres://user:long%21secret@[::1]:5432/a?password=secret',
      '[::1]:5432 / a',
    ],
    [
      'postgres',
      'postgresql://db/a?application_name=one&sslmode=disable',
      'db / a',
    ],
    ['postgres', 'postgresql://user:not/encoded@db/main', null],
    [
      'mongodb',
      'mongodb://user:p%40ss@host1,host2:27017/private?token=secret',
      'host1, host2:27017 / business',
    ],
    [
      'mongodb',
      'mongodb://node/?replicaSet=first&replicaSet=second',
      'node / business',
    ],
    [
      'mongodb',
      'mongodb+srv://cluster.example.com/?authSource=admin',
      'cluster.example.com / business',
    ],
  ] as const) {
    expect(parseConnection(driver, raw)).toBeNull()
    expect(connectionSummary(raw, 'business')).toBe(summary)
  }
  const fields = parseConnection('postgres', 'postgres://db/main')!
  const dualCredentials = 'mongodb://previous:previous@db/old'
  expect(parseConnection('mongodb', dualCredentials, true)?.authSource).toBe('')
  expect(parseConnection('mongodb', dualCredentials, false)?.authSource).toBe('old')
  expect(
    formatConnection('postgres', {
      ...fields,
      hosts: [{ host: 'host/injected', port: '' }],
    })
  ).toBe('')
  expect(
    formatConnection('postgres', {
      ...fields,
      hosts: [{ host: 'host', port: '70000' }],
    })
  ).toBe('')
})
