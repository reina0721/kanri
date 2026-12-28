// Eager base locales (zh-Hans and en) for deterministic SSR + instant initial hydration.
import zhCommon from '@/locales/zh-Hans/common.json'
import zhEditor from '@/locales/zh-Hans/editor.json'
import zhViewer from '@/locales/zh-Hans/viewer.json'
import zhDomAuth from '@/locales/zh-Hans/domains/auth.json'
import zhDomBitable from '@/locales/zh-Hans/domains/bitable.json'
import zhDomCalendar from '@/locales/zh-Hans/domains/calendar.json'
import zhDomCommon from '@/locales/zh-Hans/domains/common.json'
import zhDomDrive from '@/locales/zh-Hans/domains/drive.json'
import zhDomForms from '@/locales/zh-Hans/domains/forms.json'
import zhDomInbox from '@/locales/zh-Hans/domains/inbox.json'
import zhDomMindnotes from '@/locales/zh-Hans/domains/mindnotes.json'
import zhDomSettings from '@/locales/zh-Hans/domains/settings.json'
import zhDomShares from '@/locales/zh-Hans/domains/shares.json'
import zhDomSheets from '@/locales/zh-Hans/domains/sheets.json'
import zhDomShell from '@/locales/zh-Hans/domains/shell.json'
import zhDomTasks from '@/locales/zh-Hans/domains/tasks.json'
import zhDomTemplates from '@/locales/zh-Hans/domains/templates.json'
import zhDomWhiteboard from '@/locales/zh-Hans/domains/whiteboard.json'
import zhDomWorkspace from '@/locales/zh-Hans/domains/workspace.json'

import enCommon from '@/locales/en/common.json'
import enEditor from '@/locales/en/editor.json'
import enViewer from '@/locales/en/viewer.json'
import enDomAuth from '@/locales/en/domains/auth.json'
import enDomBitable from '@/locales/en/domains/bitable.json'
import enDomCalendar from '@/locales/en/domains/calendar.json'
import enDomCommon from '@/locales/en/domains/common.json'
import enDomDrive from '@/locales/en/domains/drive.json'
import enDomForms from '@/locales/en/domains/forms.json'
import enDomInbox from '@/locales/en/domains/inbox.json'
import enDomMindnotes from '@/locales/en/domains/mindnotes.json'
import enDomSettings from '@/locales/en/domains/settings.json'
import enDomShares from '@/locales/en/domains/shares.json'
import enDomSheets from '@/locales/en/domains/sheets.json'
import enDomShell from '@/locales/en/domains/shell.json'
import enDomTasks from '@/locales/en/domains/tasks.json'
import enDomTemplates from '@/locales/en/domains/templates.json'
import enDomWhiteboard from '@/locales/en/domains/whiteboard.json'
import enDomWorkspace from '@/locales/en/domains/workspace.json'

export type LocaleNamespaces = {
  common: Record<string, unknown>
  editor: Record<string, unknown>
  viewer: Record<string, unknown>
  kanri: Record<string, unknown>
}

export const EAGER_RESOURCES: Record<'zh-Hans' | 'en', LocaleNamespaces> = {
  'zh-Hans': {
    common: zhCommon,
    editor: zhEditor,
    viewer: zhViewer,
    kanri: {
      ...zhDomAuth,
      ...zhDomBitable,
      ...zhDomCalendar,
      ...zhDomCommon,
      ...zhDomDrive,
      ...zhDomForms,
      ...zhDomInbox,
      ...zhDomMindnotes,
      ...zhDomSettings,
      ...zhDomShares,
      ...zhDomSheets,
      ...zhDomShell,
      ...zhDomTasks,
      ...zhDomTemplates,
      ...zhDomWhiteboard,
      ...zhDomWorkspace,
    },
  },
  en: {
    common: enCommon,
    editor: enEditor,
    viewer: enViewer,
    kanri: {
      ...enDomAuth,
      ...enDomBitable,
      ...enDomCalendar,
      ...enDomCommon,
      ...enDomDrive,
      ...enDomForms,
      ...enDomInbox,
      ...enDomMindnotes,
      ...enDomSettings,
      ...enDomShares,
      ...enDomSheets,
      ...enDomShell,
      ...enDomTasks,
      ...enDomTemplates,
      ...enDomWhiteboard,
      ...enDomWorkspace,
    },
  },
}

export async function loadLazyLocale(
  locale: 'zh-Hant' | 'ja' | 'ko',
): Promise<LocaleNamespaces> {
  if (locale === 'zh-Hant') {
    const [
      common, editor, viewer,
      auth, bitable, calendar, domCommon, drive, forms, inbox,
      mindnotes, settings, shares, sheets, shell, tasks, templates, whiteboard, workspace,
    ] = await Promise.all([
      import('@/locales/zh-Hant/common.json'),
      import('@/locales/zh-Hant/editor.json'),
      import('@/locales/zh-Hant/viewer.json'),
      import('@/locales/zh-Hant/domains/auth.json'),
      import('@/locales/zh-Hant/domains/bitable.json'),
      import('@/locales/zh-Hant/domains/calendar.json'),
      import('@/locales/zh-Hant/domains/common.json'),
      import('@/locales/zh-Hant/domains/drive.json'),
      import('@/locales/zh-Hant/domains/forms.json'),
      import('@/locales/zh-Hant/domains/inbox.json'),
      import('@/locales/zh-Hant/domains/mindnotes.json'),
      import('@/locales/zh-Hant/domains/settings.json'),
      import('@/locales/zh-Hant/domains/shares.json'),
      import('@/locales/zh-Hant/domains/sheets.json'),
      import('@/locales/zh-Hant/domains/shell.json'),
      import('@/locales/zh-Hant/domains/tasks.json'),
      import('@/locales/zh-Hant/domains/templates.json'),
      import('@/locales/zh-Hant/domains/whiteboard.json'),
      import('@/locales/zh-Hant/domains/workspace.json'),
    ])
    return {
      common: common.default,
      editor: editor.default,
      viewer: viewer.default,
      kanri: {
        ...auth.default,
        ...bitable.default,
        ...calendar.default,
        ...domCommon.default,
        ...drive.default,
        ...forms.default,
        ...inbox.default,
        ...mindnotes.default,
        ...settings.default,
        ...shares.default,
        ...sheets.default,
        ...shell.default,
        ...tasks.default,
        ...templates.default,
        ...whiteboard.default,
        ...workspace.default,
      },
    }
  }

  if (locale === 'ja') {
    const [
      common, editor, viewer,
      auth, bitable, calendar, domCommon, drive, forms, inbox,
      mindnotes, settings, shares, sheets, shell, tasks, templates, whiteboard, workspace,
    ] = await Promise.all([
      import('@/locales/ja/common.json'),
      import('@/locales/ja/editor.json'),
      import('@/locales/ja/viewer.json'),
      import('@/locales/ja/domains/auth.json'),
      import('@/locales/ja/domains/bitable.json'),
      import('@/locales/ja/domains/calendar.json'),
      import('@/locales/ja/domains/common.json'),
      import('@/locales/ja/domains/drive.json'),
      import('@/locales/ja/domains/forms.json'),
      import('@/locales/ja/domains/inbox.json'),
      import('@/locales/ja/domains/mindnotes.json'),
      import('@/locales/ja/domains/settings.json'),
      import('@/locales/ja/domains/shares.json'),
      import('@/locales/ja/domains/sheets.json'),
      import('@/locales/ja/domains/shell.json'),
      import('@/locales/ja/domains/tasks.json'),
      import('@/locales/ja/domains/templates.json'),
      import('@/locales/ja/domains/whiteboard.json'),
      import('@/locales/ja/domains/workspace.json'),
    ])
    return {
      common: common.default,
      editor: editor.default,
      viewer: viewer.default,
      kanri: {
        ...auth.default,
        ...bitable.default,
        ...calendar.default,
        ...domCommon.default,
        ...drive.default,
        ...forms.default,
        ...inbox.default,
        ...mindnotes.default,
        ...settings.default,
        ...shares.default,
        ...sheets.default,
        ...shell.default,
        ...tasks.default,
        ...templates.default,
        ...whiteboard.default,
        ...workspace.default,
      },
    }
  }

  const [
    common, editor, viewer,
    auth, bitable, calendar, domCommon, drive, forms, inbox,
    mindnotes, settings, shares, sheets, shell, tasks, templates, whiteboard, workspace,
  ] = await Promise.all([
    import('@/locales/ko/common.json'),
    import('@/locales/ko/editor.json'),
    import('@/locales/ko/viewer.json'),
    import('@/locales/ko/domains/auth.json'),
    import('@/locales/ko/domains/bitable.json'),
    import('@/locales/ko/domains/calendar.json'),
    import('@/locales/ko/domains/common.json'),
    import('@/locales/ko/domains/drive.json'),
    import('@/locales/ko/domains/forms.json'),
    import('@/locales/ko/domains/inbox.json'),
    import('@/locales/ko/domains/mindnotes.json'),
    import('@/locales/ko/domains/settings.json'),
    import('@/locales/ko/domains/shares.json'),
    import('@/locales/ko/domains/sheets.json'),
    import('@/locales/ko/domains/shell.json'),
    import('@/locales/ko/domains/tasks.json'),
    import('@/locales/ko/domains/templates.json'),
    import('@/locales/ko/domains/whiteboard.json'),
    import('@/locales/ko/domains/workspace.json'),
  ])
  return {
    common: common.default,
    editor: editor.default,
    viewer: viewer.default,
    kanri: {
      ...auth.default,
      ...bitable.default,
      ...calendar.default,
      ...domCommon.default,
      ...drive.default,
      ...forms.default,
      ...inbox.default,
      ...mindnotes.default,
      ...settings.default,
      ...shares.default,
      ...sheets.default,
      ...shell.default,
      ...tasks.default,
      ...templates.default,
      ...whiteboard.default,
      ...workspace.default,
    },
  }
}
