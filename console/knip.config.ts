import type { KnipConfig } from 'knip'

const config: KnipConfig = {
  ignore: [
    'i18next.config.ts',
    'e2e/**',
    'src/components/ui/**',
    'src/components/layout/app-title.tsx',
    'src/lib/api-generated.d.ts',
    'src/tanstack-table.d.ts',
  ],
}

export default config
