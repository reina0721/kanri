import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type * as adminAPI from '@/lib/admin-api'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import type { DraftPropertyField } from './property-fields-utils'

const FIELD_TYPES: adminAPI.PropertyFieldType[] = [
  'text',
  'number',
  'select',
  'date',
  'boolean',
  'user',
]

interface PropertyFieldsEditorProps {
  fields: DraftPropertyField[]
  onChange: (next: DraftPropertyField[]) => void
  testIdPrefix?: string
}

export function PropertyFieldsEditor({
  fields,
  onChange,
  testIdPrefix = 'prop-field',
}: PropertyFieldsEditorProps) {
  const { t } = useTranslation()

  const addField = () => {
    onChange([
      ...fields,
      {
        key: '',
        label: '',
        type: 'text',
        required: false,
        optionsText: '',
        defaultValueText: '',
      },
    ])
  }

  const updateField = (idx: number, patch: Partial<DraftPropertyField>) => {
    onChange(fields.map((item, i) => (i === idx ? { ...item, ...patch } : item)))
  }

  const moveField = (idx: number, delta: -1 | 1) => {
    const target = idx + delta
    if (target < 0 || target >= fields.length) return
    const copy = [...fields]
    const [removed] = copy.splice(idx, 1)
    copy.splice(target, 0, removed)
    onChange(copy)
  }

  const removeField = (idx: number) => {
    onChange(fields.filter((_, i) => i !== idx))
  }

  return (
    <div className='space-y-3'>
      <div className='flex items-center justify-between gap-2'>
        <Label className='text-xs font-semibold'>{t('spaces.schema.fieldsLabel')}</Label>
        <Button
          type='button'
          size='sm'
          variant='outline'
          className='h-7 gap-1 text-xs'
          onClick={addField}
          data-testid={`${testIdPrefix}-add-btn`}
        >
          <Plus className='size-3.5' />
          <span>{t('spaces.schema.addFieldBtn')}</span>
        </Button>
      </div>

      {fields.length === 0 ? (
        <p className='rounded-md border border-dashed px-3 py-4 text-center text-xs text-muted-foreground'>
          {t('spaces.schema.emptyFields')}
        </p>
      ) : (
        <div className='space-y-2.5'>
          {fields.map((field, idx) => (
            <div
              key={idx}
              className='space-y-2 rounded-lg border bg-muted/20 p-3'
              data-testid={`${testIdPrefix}-row-${idx}`}
            >
              <div className='flex items-center justify-between gap-2'>
                <span className='font-mono text-[11px] text-muted-foreground'>#{idx + 1}</span>
                <div className='flex items-center gap-1'>
                  <Button
                    type='button'
                    size='icon'
                    variant='ghost'
                    className='h-6 w-6'
                    disabled={idx === 0}
                    onClick={() => moveField(idx, -1)}
                    aria-label={t('spaces.schema.moveUp')}
                    title={t('spaces.schema.moveUp')}
                  >
                    <ArrowUp className='size-3.5' />
                  </Button>
                  <Button
                    type='button'
                    size='icon'
                    variant='ghost'
                    className='h-6 w-6'
                    disabled={idx === fields.length - 1}
                    onClick={() => moveField(idx, 1)}
                    aria-label={t('spaces.schema.moveDown')}
                    title={t('spaces.schema.moveDown')}
                  >
                    <ArrowDown className='size-3.5' />
                  </Button>
                  <Button
                    type='button'
                    size='icon'
                    variant='ghost'
                    className='h-6 w-6 text-destructive'
                    aria-label={t('common.delete')}
                    title={t('common.delete')}
                    onClick={() => removeField(idx)}
                    data-testid={`${testIdPrefix}-remove-${idx}`}
                  >
                    <Trash2 className='size-3.5' />
                  </Button>
                </div>
              </div>

              <div className='grid gap-2 sm:grid-cols-3'>
                <div className='space-y-1'>
                  <Label className='text-[11px]'>{t('spaces.schema.keyLabel')}</Label>
                  <Input
                    value={field.key}
                    onChange={(e) => updateField(idx, { key: e.target.value })}
                    placeholder='department'
                    className='h-8 font-mono text-xs'
                    data-testid={`${testIdPrefix}-key-${idx}`}
                  />
                </div>
                <div className='space-y-1'>
                  <Label className='text-[11px]'>{t('spaces.schema.labelCol')}</Label>
                  <Input
                    value={field.label}
                    onChange={(e) => updateField(idx, { label: e.target.value })}
                    placeholder='Department'
                    className='h-8 text-xs'
                    data-testid={`${testIdPrefix}-label-${idx}`}
                  />
                </div>
                <div className='space-y-1'>
                  <Label className='text-[11px]'>{t('spaces.schema.typeCol')}</Label>
                  <select
                    value={field.type}
                    onChange={(e) =>
                      updateField(idx, {
                        type: e.target.value as adminAPI.PropertyFieldType,
                      })
                    }
                    className='h-8 w-full rounded-md border border-input bg-background px-2 text-xs'
                    data-testid={`${testIdPrefix}-type-${idx}`}
                  >
                    {FIELD_TYPES.map((ft) => (
                      <option key={ft} value={ft}>
                        {t(`spaces.schema.types.${ft}`)}
                      </option>
                    ))}
                  </select>
                </div>
              </div>

              <div className='grid gap-2 sm:grid-cols-2'>
                <div className='space-y-1'>
                  <Label className='text-[11px]'>{t('spaces.schema.defaultValueLabel')}</Label>
                  <Input
                    value={field.defaultValueText}
                    onChange={(e) => updateField(idx, { defaultValueText: e.target.value })}
                    placeholder={field.type === 'boolean' ? 'true / false' : ''}
                    className='h-8 font-mono text-xs'
                  />
                </div>
                <div className='flex items-center justify-between rounded-md border bg-background px-2.5 py-1.5 self-end h-8'>
                  <Label className='text-[11px]'>{t('spaces.schema.requiredLabel')}</Label>
                  <Switch
                    checked={field.required}
                    onCheckedChange={(checked) => updateField(idx, { required: checked })}
                  />
                </div>
              </div>

              {field.type === 'select' && (
                <div className='space-y-1'>
                  <Label className='text-[11px]'>{t('spaces.schema.optionsLabel')}</Label>
                  <Input
                    value={field.optionsText}
                    onChange={(e) => updateField(idx, { optionsText: e.target.value })}
                    placeholder='engineering, product, legal'
                    className='h-8 font-mono text-xs'
                    data-testid={`${testIdPrefix}-options-${idx}`}
                  />
                </div>
              )}
            </div>
          ))}
        </div>
      )}
    </div>
  )
}
