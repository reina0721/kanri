import { useQuery } from '@tanstack/react-query'
import { KeyRound } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import * as adminAPI from '@/lib/admin-api'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ConsoleHeader } from '@/components/console-header'
import { Main } from '@/components/layout/main'
import { DirectorySyncTab } from './directory-sync-tab'
import { GuestsTab } from './guests-tab'
import { ProvidersTab } from './providers-tab'
import { RegistrationTab } from './registration-tab'
import { ServiceAccountsTab } from './service-accounts-tab'

export function IdentityConsolePage() {
  const { t } = useTranslation()
  const canWrite = useAuthStore((s) =>
    s.hasPermission('admin.identity.write', 'admin.runtimeconfig.write'),
  )

  const fedCfgQ = useQuery({
    queryKey: ['rc-namespace', 'identity.federation'],
    queryFn: () => adminAPI.getRuntimeConfigNamespace('identity.federation'),
  })

  const pkCfgQ = useQuery({
    queryKey: ['rc-namespace', 'identity.passkeys'],
    queryFn: () => adminAPI.getRuntimeConfigNamespace('identity.passkeys'),
  })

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

        <Tabs defaultValue='providers' className='space-y-4'>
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
            />
          </TabsContent>

          <TabsContent value='directory-sync'>
            <DirectorySyncTab canWrite={canWrite} federationCfg={fedCfgQ.data} />
          </TabsContent>

          <TabsContent value='guests'>
            <GuestsTab canWrite={canWrite} federationCfg={fedCfgQ.data} />
          </TabsContent>

          <TabsContent value='service-accounts'>
            <ServiceAccountsTab canWrite={canWrite} federationCfg={fedCfgQ.data} />
          </TabsContent>

          <TabsContent value='registration'>
            <RegistrationTab canWrite={canWrite} />
          </TabsContent>
        </Tabs>
      </Main>
    </>
  )
}
