import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2, Save, SlidersHorizontal } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { PropertyFieldsEditor } from './property-fields-editor'
import {
  fromDraftPropertyFields,
  toDraftPropertyFields,
  type DraftPropertyField,
} from './property-fields-utils'

interface PropertySchemaSheetProps {
  space: adminAPI.Space | null
  open: boolean
  onOpenChange: (open: boolean) => void
}

function PropertySchemaForm({
  space,
  initialFields,
  onSaved,
}: {
  space: adminAPI.Space
  initialFields: adminAPI.PropertyFieldDef[]
  onSaved: () => void
}) {
  const { t } = useTranslation()
  const [drafts, setDrafts] = useState<DraftPropertyField[]>(() =>
    toDraftPropertyFields(initialFields),
  )

  const saveMut = useMutation({
    mutationFn: () =>
      adminAPI.putSpacePropertySchema(space.spaceId, fromDraftPropertyFields(drafts)),
    onSuccess: () => {
      toast.success(t('spaces.schema.savedToast'))
      onSaved()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  return (
    <div className='space-y-4'>
      <PropertyFieldsEditor
        fields={drafts}
        onChange={setDrafts}
        testIdPrefix='space-schema-field'
      />
      <div className='flex justify-end border-t pt-3'>
        <Button
          type='button'
          disabled={saveMut.isPending}
          onClick={() => saveMut.mutate()}
          data-testid='space-schema-save-btn'
        >
          {saveMut.isPending ? (
            <Loader2 className='mr-1.5 size-4 animate-spin' />
          ) : (
            <Save className='mr-1.5 size-4' />
          )}
          {saveMut.isPending ? t('common.saving') : t('common.save')}
        </Button>
      </div>
    </div>
  )
}

export function PropertySchemaSheet({ space, open, onOpenChange }: PropertySchemaSheetProps) {
  const { t } = useTranslation()
  const qc = useQueryClient()

  const schemaQ = useQuery({
    queryKey: ['space-property-schema', space?.spaceId],
    queryFn: () => adminAPI.getSpacePropertySchema(space!.spaceId),
    enabled: open && Boolean(space),
  })

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent
        className='w-full overflow-y-auto sm:max-w-xl'
        data-testid='space-property-schema-sheet'
      >
        <SheetHeader className='pb-2'>
          <SheetTitle className='flex items-center gap-2 text-base'>
            <SlidersHorizontal className='size-4 text-primary' />
            <span>
              {t('spaces.schema.sheetTitle', { name: space?.name || '' })}
            </span>
          </SheetTitle>
          <SheetDescription>{t('spaces.schema.sheetDesc')}</SheetDescription>
        </SheetHeader>

        <div className='px-4 pb-6'>
          {schemaQ.isLoading || !space ? (
            <div className='flex justify-center py-10 text-muted-foreground'>
              <Loader2 className='size-5 animate-spin' />
            </div>
          ) : (
            <PropertySchemaForm
              key={`${space.spaceId}-${schemaQ.dataUpdatedAt}`}
              space={space}
              initialFields={schemaQ.data?.fields ?? []}
              onSaved={() => {
                void qc.invalidateQueries({
                  queryKey: ['space-property-schema', space.spaceId],
                })
                onOpenChange(false)
              }}
            />
          )}
        </div>
      </SheetContent>
    </Sheet>
  )
}
