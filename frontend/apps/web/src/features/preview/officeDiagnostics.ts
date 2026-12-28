import type { TFunction } from 'i18next'

export interface OfficeDiagnostic {
  title: string
  hint?: string
  retryable: boolean
  icon: 'lock' | 'warn'
}

export function mapOfficeErrorDiagnostic(
  errorCode: string | undefined,
  timedOut: boolean,
  fallbackError: string | null,
  t: TFunction,
): OfficeDiagnostic {
  const normalizedCode = errorCode?.replace(/^renderer\./, '')
  if (timedOut || normalizedCode === 'timeout') {
    return {
      title: t('viewer.officeTimeout'),
      hint: t('viewer.officeErrorTimeoutHint'),
      retryable: true,
      icon: 'warn',
    }
  }
  switch (normalizedCode) {
    case 'client_only':
      return {
        title: t('viewer.officeErrorClientOnly'),
        hint: t('viewer.officeErrorClientOnlyHint'),
        retryable: false,
        icon: 'warn',
      }
    case 'password_protected':
      return {
        title: t('viewer.officeErrorPasswordProtected'),
        hint: t('viewer.officeErrorPasswordProtectedHint'),
        retryable: false,
        icon: 'lock',
      }
    case 'file_too_large':
      return {
        title: t('viewer.officeErrorFileTooLarge'),
        hint: t('viewer.officeErrorFileTooLargeHint'),
        retryable: false,
        icon: 'warn',
      }
    case 'corrupted_archive':
      return {
        title: t('viewer.officeErrorCorrupted'),
        hint: t('viewer.officeErrorCorruptedHint'),
        retryable: false,
        icon: 'warn',
      }
    case 'format_disabled':
      return {
        title: t('viewer.officeErrorFormatDisabled'),
        hint: t('viewer.officeErrorFormatDisabledHint'),
        retryable: false,
        icon: 'lock',
      }
    case 'unsupported_format':
      return {
        title: t('previewExt.officeErrorUnsupportedFormat'),
        hint: t('previewExt.officeErrorUnsupportedFormatHint'),
        retryable: false,
        icon: 'warn',
      }
    case 'converter_unavailable':
      return {
        title: t('viewer.officeErrorConverterUnavailable'),
        hint: t('viewer.officeErrorConverterUnavailableHint'),
        retryable: true,
        icon: 'warn',
      }
    case 'conversion_failed':
      return {
        title: t('viewer.officeRenderFailed'),
        hint: t('viewer.officeErrorConversionFailedHint'),
        retryable: true,
        icon: 'warn',
      }
    case 'rasterizer_unavailable':
      return {
        title: t('viewer.officeErrorRasterizerUnavailable'),
        hint: t('viewer.officeErrorRasterizerUnavailableHint'),
        retryable: true,
        icon: 'warn',
      }
    default:
      return {
        title: fallbackError || t('viewer.officeRenderFailed'),
        retryable: true,
        icon: 'warn',
      }
  }
}

export function formatConverterEngineLabel(
  engine: string | undefined,
  t: TFunction,
): string | null {
  const normalized = (engine || '').toLowerCase()
  if (!normalized) return null
  if (normalized === 'gotenberg') return t('viewer.engineGotenberg')
  if (normalized === 'libreoffice_cli' || normalized === 'libreoffice') {
    return t('viewer.engineLibreOffice')
  }
  if (normalized === 'builtin') return t('viewer.engineBuiltin')
  if (normalized === 'browser_native') return t('viewer.engineBrowserCanvas')
  return engine || null
}
