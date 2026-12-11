import type * as adminAPI from '@/lib/admin-api'

export interface DraftPropertyField {
  key: string
  label: string
  type: adminAPI.PropertyFieldType
  required: boolean
  optionsText: string
  defaultValueText: string
}

export function toDraftPropertyFields(fields?: adminAPI.PropertyFieldDef[]): DraftPropertyField[] {
  return (fields ?? []).map((f) => ({
    key: f.key,
    label: f.label,
    type: f.type,
    required: Boolean(f.required),
    optionsText: (f.options ?? []).join(', '),
    defaultValueText:
      f.defaultValue === undefined || f.defaultValue === null ? '' : String(f.defaultValue),
  }))
}

export function fromDraftPropertyFields(
  drafts: DraftPropertyField[],
): adminAPI.PropertyFieldDef[] {
  return drafts
    .filter((d) => d.key.trim() && d.label.trim())
    .map((d) => {
      const options =
        d.type === 'select'
          ? d.optionsText
              .split(',')
              .map((s) => s.trim())
              .filter(Boolean)
          : undefined
      let defaultValue: unknown = undefined
      const rawDef = d.defaultValueText.trim()
      if (rawDef !== '') {
        if (d.type === 'number') {
          const n = Number(rawDef)
          if (!Number.isNaN(n)) defaultValue = n
        } else if (d.type === 'boolean') {
          defaultValue = rawDef.toLowerCase() === 'true'
        } else {
          defaultValue = rawDef
        }
      }
      return {
        key: d.key.trim(),
        label: d.label.trim(),
        type: d.type,
        required: d.required,
        options: options && options.length > 0 ? options : undefined,
        defaultValue,
      }
    })
}
