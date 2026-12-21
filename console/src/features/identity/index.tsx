import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { AlertCircle, KeyRound, RefreshCw } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ConsoleHeader } from '@/components/console-header'
import { Main } from '@/components/layout/main'
import { DirectorySyncTab } from './directory-sync-tab'
import { GuestsTab } from './guests-tab'
import { ProvidersTab } from './providers-tab'
import { RegistrationTab } from './registration-tab'
import { ServiceAccountsTab } from './service-accounts-tab'

export type IdentityTab =
  | 'providers'
  | 'directory-sync'
  | 'guests'
  | 'service-accounts'
  | 'registration'

interface IdentityConsolePageProps {
  initialTab?: IdentityTab
  onTabChange?: (tab: IdentityTab) => void
}

export function IdentityConsolePage({
  initialTab = 'providers',
  onTabChange,
}: IdentityConsolePageProps = {}) {
  const { t } = useTranslation()
  const canWrite = useAuthStore((s) =>
    s.hasPermission('admin.identity.write', 'admin.runtimeconfig.write'),
  )
  const [activeTab, setActiveTab] = useState<IdentityTab>(initialTab)
  const [prevInitialTab, setPrevInitialTab] = useState<IdentityTab>(initialTab)
  if (prevInitialTab !== initialTab) {
    setPrevInitialTab(initialTab)
    setActiveTab(initialTab)
  }

  const fedCfgQ = useQuery({
    queryKey: ['rc-namespace', 'identity.federation'],
    queryFn: () => adminAPI.getRuntimeConfigNamespace('identity.federation'),
  })

  const pkCfgQ = useQuery({
    queryKey: ['rc-namespace', 'identity.passkeys'],
    queryFn: () => adminAPI.getRuntimeConfigNamespace('identity.passkeys'),
  })

  const federationReady = Boolean(fedCfgQ.data) && !fedCfgQ.isError
  const passkeysReady = Boolean(pkCfgQ.data) && !pkCfgQ.isError

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6' data-testid='identity-page'>
        <div className='flex flex-wrap items-center justify-between gap-4'>
          <div>
            <h1 className='flex items-center gap-2 text-2xl font-bold tracking-tight'>
              <KeyRound className='size-6 text-primary' />
              <span>{t('identity.title')}</span>
            </h1>
            <p className='text-sm text-muted-foreground'>{t('identity.subtitle')}</p>
          </div>
          {fedCfgQ.data && (
            <Badge variant='outline' className='font-mono text-xs'>
              identity.federation · v{fedCfgQ.data.version}
            </Badge>
          )}
        </div>

        {(fedCfgQ.isError || pkCfgQ.isError) && (
          <div className='flex flex-wrap items-center justify-between gap-2 rounded-lg border border-destructive/40 bg-destructive/5 p-3 text-xs text-destructive'>
            <div className='flex items-center gap-2'>
              <AlertCircle className='size-4 shrink-0' />
              <span>
                {parseAdminError(fedCfgQ.error ?? pkCfgQ.error).message}
              </span>
            </div>
            <Button
              type='button'
              size='sm'
              variant='outline'
              onClick={() => {
                if (fedCfgQ.isError) void fedCfgQ.refetch()
                if (pkCfgQ.isError) void pkCfgQ.refetch()
              }}
            >
              <RefreshCw className='mr-1.5 size-3.5' />
              {t('common.retry')}
            </Button>
          </div>
        )}

        <Tabs
          value={activeTab}
          onValueChange={(v) => {
            const next = v as IdentityTab
            setActiveTab(next)
            onTabChange?.(next)
          }}
          className='space-y-4'
        >
          <TabsList className='flex-wrap'>
            <TabsTrigger value='providers' data-testid='identity-tab-providers'>
              {t('identity.tabs.providers')}
            </TabsTrigger>
            <TabsTrigger value='directory-sync' data-testid='identity-tab-directory'>
              {t('identity.tabs.directorySync')}
            </TabsTrigger>
            <TabsTrigger value='guests' data-testid='identity-tab-guests'>
              {t('identity.tabs.guests')}
            </TabsTrigger>
            <TabsTrigger value='service-accounts' data-testid='identity-tab-sa'>
              {t('identity.tabs.serviceAccounts')}
            </TabsTrigger>
            <TabsTrigger value='registration' data-testid='identity-tab-registration'>
              {t('identity.tabs.registration')}
            </TabsTrigger>
          </TabsList>

          <TabsContent value='providers'>
            <ProvidersTab
              canWrite={canWrite}
              federationCfg={fedCfgQ.data}
              passkeysCfg={pkCfgQ.data}
              federationReady={federationReady}
              passkeysReady={passkeysReady}
            />
          </TabsContent>

          <TabsContent value='directory-sync'>
            <DirectorySyncTab
              canWrite={canWrite}
              federationCfg={fedCfgQ.data}
              federationReady={federationReady}
            />
          </TabsContent>

          <TabsContent value='guests'>
            <GuestsTab
              canWrite={canWrite}
              federationCfg={fedCfgQ.data}
              federationReady={federationReady}
            />
          </TabsContent>

          <TabsContent value='service-accounts'>
            <ServiceAccountsTab
              canWrite={canWrite}
              federationCfg={fedCfgQ.data}
              federationReady={federationReady}
            />
          </TabsContent>

          <TabsContent value='registration'>
            <RegistrationTab canWrite={canWrite} />
          </TabsContent>
        </Tabs>
      </Main>
    </>
  )
}
