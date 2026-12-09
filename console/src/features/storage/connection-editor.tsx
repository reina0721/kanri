import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  connectionTemplates,
  emptyConnection,
  formatConnection,
  parseConnection,
  postgresTlsModes,
  type ConnectionDriver,
  type ConnectionFields,
  type HostPort,
} from './connection-string'

interface ConnectionEditorProps {
  driver: ConnectionDriver
  id: string
  value: string
  onChange: (
    value: string,
    credentials?: { username?: string; password: string }
  ) => void
  disabled: boolean
  separateCredentials?: boolean
}

const selectStyle =
  'h-9 w-full rounded-md border border-input bg-background px-2 text-sm'

function PostgresIdentifierInput({ id, value, onChange }: {
  id: string
  value: string
  onChange: (value: string) => void
}) {
  const [editingText, setEditingText] = useState<string>()
  return (
    <Input
      id={id}
      value={editingText ?? value}
      autoComplete='off'
      onChange={(event) => {
        const text = event.currentTarget.value
        const identifier = text.trim()
        setEditingText(text === identifier ? undefined : text)
        onChange(identifier)
      }}
      onBlur={() => setEditingText(undefined)}
    />
  )
}

export function ConnectionEditor({
  driver,
  id,
  value,
  onChange,
  disabled,
  separateCredentials = false,
}: ConnectionEditorProps) {
  const { t } = useTranslation()
  const parsed = parseConnection(driver, value, separateCredentials)
  const [raw, setRaw] = useState(
    () => !parsed || Boolean(parsed.embeddedPassword)
  )
  const [draft, setDraft] = useState<ConnectionFields>(() => parsed ?? { ...emptyConnection })
  const [visible, setVisible] = useState(false)
  const [rawEdited, setRawEdited] = useState(false)

  function changeField<K extends keyof ConnectionFields>(
    key: K,
    next: ConnectionFields[K]
  ) {
    const updated = { ...draft, [key]: next }
    setDraft(updated)
    onChange(formatConnection(driver, updated))
  }

  function changeHost(index: number, key: keyof HostPort, next: string) {
    changeField(
      'hosts',
      draft.hosts.map((entry, i) =>
        i === index ? { ...entry, [key]: next } : entry
      )
    )
  }

  const keys: Array<Exclude<keyof ConnectionFields, 'hosts'>> =
    driver === 'postgres'
      ? ['database', 'username', 'sslmode']
      : ['replicaSet', 'authSource']
  function editFields() {
    if (!raw || !parsed) return
    const { embeddedPassword, ...fields } = parsed
    if (value || rawEdited) setDraft(fields)
    if (embeddedPassword !== undefined) {
      onChange(formatConnection(driver, fields), {
        username: driver === 'mongodb' ? fields.username : undefined,
        password: embeddedPassword,
      })
    }
    setRaw(false)
    setVisible(false)
  }

  function editRaw() {
    if (raw) return
    setRawEdited(false)
    setVisible(Boolean(parsed && !parsed.embeddedPassword))
    setRaw(true)
  }

  return (
    <fieldset
      disabled={disabled}
      className='min-w-0 space-y-3 rounded-lg border p-3 sm:col-span-2'
    >
      <legend className='px-1 text-xs font-medium'>
        {t('storage.connection.title')}
      </legend>
      <div className='flex flex-wrap items-center gap-2'>
        <Button
          type='button'
          size='sm'
          variant={raw ? 'outline' : 'secondary'}
          aria-pressed={!raw}
          disabled={raw && !parsed}
          onClick={editFields}
        >
          {t('storage.connection.fields')}
        </Button>
        <Button
          type='button'
          size='sm'
          variant={raw ? 'secondary' : 'outline'}
          aria-pressed={raw}
          onClick={editRaw}
        >
          {t('storage.connection.raw')}
        </Button>
        {!value &&
          (raw ||
            (draft.hosts.length === 1 &&
              !draft.hosts[0].host &&
              !draft.hosts[0].port &&
              keys.every((key) => !draft[key]))) && (
            <Button
              type='button'
              size='sm'
              variant='outline'
              onClick={() => {
                const example = connectionTemplates[driver]
                setDraft(parseConnection(driver, example)!)
                setVisible(true)
                onChange(example)
              }}
            >
              {t('storage.connection.template')}
            </Button>
          )}
      </div>
      {raw ? (
        <div className='space-y-1.5'>
          <Label htmlFor={id}>{driver === 'postgres' ? 'DSN' : 'URI'}</Label>
          <div className='flex items-center gap-2'>
            <Input
              id={id}
              value={value}
              type={visible ? 'text' : 'password'}
              autoComplete='off'
              spellCheck={false}
              required
              placeholder={connectionTemplates[driver]}
              onChange={(e) => {
                setRawEdited(true)
                onChange(e.target.value)
              }}
              className='font-mono text-xs'
            />
            <Button
              type='button'
              size='sm'
              variant='outline'
              aria-pressed={visible}
              onClick={() => setVisible(!visible)}
            >
              {t(
                visible ? 'storage.connection.hide' : 'storage.connection.show'
              )}
            </Button>
          </div>
          {!parsed && (
            <p className='text-xs text-muted-foreground'>
              {t('storage.connection.rawOnly')}
            </p>
          )}
        </div>
      ) : (
        <div className='grid gap-3 sm:grid-cols-2'>
          {draft.hosts.map((address, index) => (
            <div
              key={index}
              className='grid items-end gap-2 sm:col-span-2 sm:grid-cols-[1fr_7rem_auto]'
            >
              {(['host', 'port'] as const).map((key) => (
                <div key={key} className='space-y-1.5'>
                  <Label htmlFor={`${id}-${key}-${index}`}>
                    {t(`storage.connection.${key}`)}
                    {draft.hosts.length > 1 && ` ${index + 1}`}
                  </Label>
                  <Input
                    id={`${id}-${key}-${index}`}
                    value={address[key]}
                    required={key === 'host'}
                    autoComplete='off'
                    placeholder={
                      key === 'port'
                        ? driver === 'postgres'
                          ? '5432'
                          : '27017'
                        : undefined
                    }
                    onChange={(e) => changeHost(index, key, e.target.value)}
                  />
                </div>
              ))}
              {draft.hosts.length > 1 && (
                <Button
                  type='button'
                  size='sm'
                  variant='ghost'
                  onClick={() =>
                    changeField(
                      'hosts',
                      draft.hosts.filter((_, i) => i !== index)
                    )
                  }
                >
                  {t('storage.connection.removeHost', { number: index + 1 })}
                </Button>
              )}
            </div>
          ))}
          {driver === 'mongodb' && (
            <Button
              type='button'
              size='sm'
              variant='outline'
              className='justify-self-start sm:col-span-2'
              onClick={() =>
                changeField('hosts', [...draft.hosts, { host: '', port: '' }])
              }
            >
              {t('storage.connection.addHost')}
            </Button>
          )}
          {keys.map((key) => (
            <div key={key} className='space-y-1.5'>
              <Label htmlFor={`${id}-${key}`}>
                {t(`storage.connection.${key}`)}
              </Label>
              {key === 'sslmode' ? (
                <select
                  id={`${id}-${key}`}
                  value={draft[key]}
                  className={selectStyle}
                  onChange={(e) => changeField(key, e.target.value)}
                >
                  <option value=''>
                    {t('storage.connection.driverDefault')}
                  </option>
                  {postgresTlsModes.map((mode) => (
                    <option key={mode} value={mode}>
                      {mode}
                    </option>
                  ))}
                </select>
              ) : driver === 'postgres' && (key === 'username' || key === 'database') ? (
                <PostgresIdentifierInput
                  id={`${id}-${key}`}
                  value={draft[key]}
                  onChange={(identifier) => changeField(key, identifier)}
                />
              ) : (
                <Input
                  id={`${id}-${key}`}
                  value={draft[key]}
                  autoComplete='off'
                  onChange={(e) => changeField(key, e.target.value)}
                />
              )}
            </div>
          ))}
          {draft.hosts.some(({ host }) => host) && !value && (
            <p role='alert' className='text-xs text-destructive sm:col-span-2'>
              {t('storage.connection.invalidAddress')}
            </p>
          )}
        </div>
      )}
    </fieldset>
  )
}
