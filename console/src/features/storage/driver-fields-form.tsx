import { Lock } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { DriverMeta } from '@/lib/admin-api'
import { Badge } from '@/components/ui/badge'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { ConnectionEditor } from './connection-editor'

interface DriverFieldsFormProps {
  driver?: DriverMeta
  values: Record<string, unknown>
  onChange: (next: Record<string, unknown>) => void
  hasSecrets?: Record<string, boolean>
  idPrefix: string
  disabled?: boolean
}

export function DriverFieldsForm({
  driver,
  values,
  onChange,
  hasSecrets,
  idPrefix,
  disabled = false,
}: DriverFieldsFormProps) {
  const { t } = useTranslation()
  const fields = driver?.fields ?? []

  if (fields.length === 0) {
    return (
      <p className='rounded-md border border-dashed px-3 py-2.5 text-xs text-muted-foreground'>
        {t('storage.stores.noConfigFields')}
      </p>
    )
  }

  const updateKey = (key: string, val: unknown) => {
    onChange({ ...values, [key]: val })
  }

  return (
    <div className='grid gap-3 sm:grid-cols-2'>
      {fields.map((field) => {
        const inputId = `${idPrefix}-${field.key}`
        const isSecret = field.type === 'secret' || Boolean(field.sensitive)
        const secretStored = Boolean(isSecret && hasSecrets?.[field.key])
        const rawValue = values[field.key]

        if ((driver?.driver === 'postgres' && field.key === 'dsn') ||
            (driver?.driver === 'mongodb' && field.key === 'uri')) {
          return (
            <ConnectionEditor key={inputId} id={inputId} driver={driver.driver}
              value={typeof rawValue === 'string' ? rawValue : ''}
              separateCredentials={Boolean(values.username || values.password || hasSecrets?.password)}
              onChange={(next, imported) => {
                const config = { ...values, [field.key]: next }
                if (imported) {
                  if (imported.username && !config.username) config.username = imported.username
                  if (!config.password && !hasSecrets?.password) config.password = imported.password
                }
                onChange(config)
              }}
              disabled={disabled} />
          )
        }

        if (field.type === 'bool') {
          const isLocalEncrypt = driver?.driver === 'local' && field.key === 'encryptAtRest'
          return (
            <div
              key={field.key}
              className='flex items-center justify-between gap-3 rounded-lg border px-3 py-2 sm:col-span-2'
            >
              <div className='space-y-0.5'>
                <Label htmlFor={inputId} className='text-xs font-medium'>
                  {isLocalEncrypt ? t('storage.localEncryption.label') : field.key}
                </Label>
                {isLocalEncrypt && (
                  <p className='text-[11px] text-muted-foreground'>
                    {t('storage.localEncryption.hint')}
                  </p>
                )}
              </div>
              <Switch
                id={inputId}
                checked={Boolean(rawValue)}
                onCheckedChange={(checked) => updateKey(field.key, checked)}
                disabled={disabled}
                data-testid={`driver-field-${field.key}`}
              />
            </div>
          )
        }

        if (field.type === 'multiline') {
          return (
            <div key={field.key} className='space-y-1.5 sm:col-span-2'>
              <Label htmlFor={inputId} className='flex items-center gap-1.5 text-xs'>
                <span className='font-mono'>{field.key}</span>
                {field.required && <span className='text-destructive'>*</span>}
              </Label>
              <Textarea
                id={inputId}
                value={rawValue === undefined || rawValue === null ? '' : String(rawValue)}
                onChange={(e) => updateKey(field.key, e.target.value)}
                placeholder={field.placeholder || ''}
                rows={3}
                disabled={disabled}
                className='font-mono text-xs'
              />
            </div>
          )
        }

        if (field.type === 'enum' && (field.options?.length ?? 0) > 0) {
          const isS3UploadMode = driver?.driver === 's3' && field.key === 'uploadMode'
          const isS3SseMode = driver?.driver === 's3' && field.key === 'sseMode'
          return (
            <div
              key={field.key}
              className={isS3UploadMode || isS3SseMode ? 'space-y-1.5 sm:col-span-2' : 'space-y-1.5'}
            >
              <Label htmlFor={inputId} className='flex items-center gap-1.5 text-xs'>
                <span className='font-mono'>
                  {isS3UploadMode
                    ? t('storage.s3UploadMode.label')
                    : isS3SseMode
                      ? t('storage.s3Encryption.modeLabel')
                      : field.key}
                </span>
                {field.required && <span className='text-destructive'>*</span>}
              </Label>
              <select
                id={inputId}
                value={rawValue === undefined || rawValue === null ? '' : String(rawValue)}
                onChange={(e) => updateKey(field.key, e.target.value)}
                disabled={disabled}
                className='h-9 w-full rounded-md border border-input bg-background px-2.5 text-xs'
                data-testid={`driver-field-${field.key}`}
              >
                {(field.options ?? []).map((opt) => (
                  <option key={opt} value={opt}>
                    {isS3UploadMode
                      ? t(`storage.s3UploadMode.options.${opt}`, { defaultValue: opt })
                      : isS3SseMode
                        ? t(`storage.s3Encryption.options.${opt}`, { defaultValue: opt })
                        : opt}
                  </option>
                ))}
              </select>
              {isS3UploadMode && (
                <p className='text-[11px] text-muted-foreground'>
                  {t('storage.s3UploadMode.hint')}
                </p>
              )}
              {isS3SseMode && (
                <p className='text-[11px] text-muted-foreground'>
                  {t('storage.s3Encryption.hint')}
                </p>
              )}
            </div>
          )
        }

        const isS3KmsKey = driver?.driver === 's3' && field.key === 'sseKmsKeyId'
        const kmsDisabled = isS3KmsKey && values.sseMode !== 'sse-kms'

        const isFullWidth =
          field.key === 'path' ||
          field.key === 'dsn' ||
          field.key === 'uri' ||
          field.key === 'endpoint' ||
          field.key === 'root' ||
          field.key === 'publicBaseUrl' ||
          isS3KmsKey

        const localize = (driver?.driver === 'mongodb' && (field.key === 'username' || field.key === 'database')) ||
          ((driver?.driver === 'mongodb' || driver?.driver === 'postgres') && field.key === 'password')

        return (
          <div
            key={field.key}
            className={isFullWidth ? 'space-y-1.5 sm:col-span-2' : 'space-y-1.5'}
          >
            <div className='flex items-center justify-between gap-2'>
              <Label htmlFor={inputId} className='flex items-center gap-1.5 text-xs'>
                <span className='font-mono'>
                  {isS3KmsKey
                    ? t('storage.s3Encryption.kmsKeyIdLabel')
                    : localize
                      ? t(`storage.connection.${field.key}`)
                      : field.key}
                </span>
                {field.required && !secretStored && <span className='text-destructive'>*</span>}
              </Label>
              {secretStored && (
                <Badge variant='secondary' className='gap-1 text-[10px]'>
                  <Lock className='size-2.5' />
                  {t('storage.stores.secretStoredBadge')}
                </Badge>
              )}
            </div>
            <Input
              id={inputId}
              type={isSecret ? 'password' : field.type === 'int' ? 'number' : 'text'}
              value={rawValue === undefined || rawValue === null ? '' : String(rawValue)}
              onChange={(e) => updateKey(field.key, e.target.value)}
              placeholder={
                secretStored
                  ? t('storage.stores.secretPreservedHint')
                  : isS3KmsKey
                    ? t('storage.s3Encryption.kmsKeyIdPlaceholder')
                    : field.placeholder || ''
              }
              required={Boolean(field.required && !secretStored)}
              disabled={disabled || kmsDisabled}
              className='font-mono text-xs'
              data-testid={`driver-field-${field.key}`}
            />
          </div>
        )
      })}
    </div>
  )
}
