import { useFavoritesStore } from '@/stores/favorites'
import { FileText, Folder, Star } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'

export function FavoritesPanel() {
  const { t } = useTranslation('kanri')
  const items = useFavoritesStore((s) => s.items)
  const navigate = useNavigate()

  if (items.length === 0) {
    return (
      <div className="flex flex-col items-center justify-center gap-2 p-6 text-center text-xs text-muted-foreground">
        <Star className="size-6 opacity-40" />
        <span>{t('common.empty')}</span>
      </div>
    )
  }

  return (
    <div className="space-y-1 p-2">
      {items.map((item) => (
        <button
          key={`${item.spaceId}-${item.nodeId}`}
          type="button"
          onClick={() => navigate(`/s/${item.spaceId}/node/${item.nodeId}`)}
          className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm hover:bg-muted-surface/70"
        >
          {item.nodeKind === 'folder' ? (
            <Folder className="size-4 shrink-0 text-amber-500" />
          ) : (
            <FileText className="size-4 shrink-0 text-primary" />
          )}
          <div className="min-w-0 flex-1">
            <p className="truncate leading-tight">{item.nodeName || item.nodeId}</p>
            {item.spaceName && (
              <p className="truncate text-[11px] text-muted-foreground">{item.spaceName}</p>
            )}
          </div>
        </button>
      ))}
    </div>
  )
}
