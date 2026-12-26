/* eslint-disable */
// Auto-generated site-config projection from backend/extensions/catalog/serverfull/openapi.generated.json.
import type { components as RootComponents, paths as RootPaths } from './openapi.d.ts'

export type paths = Pick<RootPaths, '/api/v1/site/config'>
export type components = RootComponents
export type SiteConfigResponse = paths['/api/v1/site/config']['get']['responses'][200]['content']['application/json']
