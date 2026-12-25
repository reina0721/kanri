import { Avatar, AvatarFallback, AvatarImage } from '@kanri/design-system/office'
import { resolveApiUrl } from '@/lib/api/client'
import { useUserDirectoryStore } from '@/stores/userDirectory'
import { Briefcase, Building2, Mail } from 'lucide-react'
import { useEffect, useState } from 'react'

interface EmployeeProfileCardProps {
  accountId: string
  children: React.ReactNode
}

export function EmployeeProfileCard({ accountId, children }: EmployeeProfileCardProps) {
  const user = useUserDirectoryStore((s) => s.usersById[accountId])
  const resolveIds = useUserDirectoryStore((s) => s.resolveIds)
  const [open, setOpen] = useState(false)

  useEffect(() => {
    if (open && !user && accountId) {
      void resolveIds([accountId])
    }
  }, [open, user, accountId, resolveIds])

  const displayName = user?.nickname?.trim() || user?.username?.trim() || accountId
  const initials = displayName.slice(0, 2).toUpperCase()

  return (
    <span
      className="relative inline-flex"
      onMouseEnter={() => setOpen(true)}
      onMouseLeave={() => setOpen(false)}
    >
      <span
        onClick={() => setOpen((v) => !v)}
        className="cursor-pointer"
      >
        {children}
      </span>
      {open && (
        <div
          className="absolute left-0 top-full z-40 mt-1.5 w-64 rounded-2xl border bg-popover p-4 text-left shadow-lg"
          data-testid={`employee-card-${accountId}`}
        >
          <div className="flex items-center gap-3">
            <Avatar className="size-10">
              {user?.avatar && <AvatarImage src={resolveApiUrl(user.avatar)} alt={displayName} />}
              <AvatarFallback className="bg-primary/12 text-xs font-semibold text-primary">
                {initials}
              </AvatarFallback>
            </Avatar>
            <div className="min-w-0">
              <p className="truncate text-sm font-semibold text-foreground">{displayName}</p>
              {user?.username && (
                <p className="truncate text-xs text-muted-foreground">@{user.username}</p>
              )}
            </div>
          </div>
          {(user?.department || user?.jobTitle || user?.email) && (
            <div className="mt-3 space-y-1.5 border-t pt-2.5 text-xs text-muted-foreground">
              {user.department && (
                <p className="flex items-center gap-1.5 truncate">
                  <Building2 className="size-3.5 shrink-0" />
                  <span className="truncate">{user.department}</span>
                </p>
              )}
              {user.jobTitle && (
                <p className="flex items-center gap-1.5 truncate">
                  <Briefcase className="size-3.5 shrink-0" />
                  <span className="truncate">{user.jobTitle}</span>
                </p>
              )}
              {user.email && (
                <p className="flex items-center gap-1.5 truncate">
                  <Mail className="size-3.5 shrink-0" />
                  <span className="truncate">{user.email}</span>
                </p>
              )}
            </div>
          )}
          {user?.signature && (
            <p className="mt-2.5 border-t pt-2 text-[11px] italic text-muted-foreground">
              {user.signature}
            </p>
          )}
        </div>
      )}
    </span>
  )
}
