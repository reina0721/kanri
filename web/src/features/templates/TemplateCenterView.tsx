import { Button } from '@kanri/design-system/office'
import { mapApiError } from '@/lib/api/errors'
import * as nodesAPI from '@/lib/api/nodes'
import { getPersonalSpace } from '@/lib/api/spaces'
import * as templatesAPI from '@/lib/api/templates'
import type { DocTemplate } from '@kanri/contracts-sdk'
import { useSpacesStore } from '@/stores/spaces'
import {
  AlertTriangle,
  BookOpen,
  CalendarDays,
  FileText,
  FolderKanban,
  LayoutTemplate,
  Loader2,
  Target,
  Table2,
  Users,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'

interface BuiltinTemplate {
  id: string
  kind: 'doc' | 'bitable'
  category: 'product' | 'meetings' | 'engineering' | 'team'
  icon: typeof FileText
  titleEn: string
  titleZh: string
  descEn: string
  descZh: string
  filename: string
  content: string
}

const BUILTIN_TEMPLATES: BuiltinTemplate[] = [
  {
    id: 'prd',
    kind: 'doc',
    category: 'product',
    icon: FileText,
    titleEn: 'Product Requirements (PRD)',
    titleZh: '产品需求文档 (PRD)',
    descEn: 'Background, goals, user stories, acceptance criteria, and milestone schedule.',
    descZh: '包含背景目标、用户故事、验收标准与上线里程碑的标准 PRD 模板。',
    filename: 'PRD-Specification.md',
    content: `# Product Requirements Document\n\n## 1. Background & Problem\n- What user pain point are we solving?\n\n## 2. Goals & Success Metrics\n| Metric | Current | Target |\n| --- | --- | --- |\n| Activation Rate | — | — |\n\n## 3. User Stories & Scope\n- [ ] Core workflow\n- [ ] Edge cases & permissions\n\n## 4. Milestones\n- Design review:\n- Launch target:\n`,
  },
  {
    id: 'meeting',
    kind: 'doc',
    category: 'meetings',
    icon: CalendarDays,
    titleEn: 'Meeting Notes & Action Items',
    titleZh: '高效会议纪要',
    descEn: 'Agenda, attendees, key decisions, and trackable action item checkboxes.',
    descZh: '议程、参会人、核心结论以及可同步至任务中心的行动项清单。',
    filename: 'Meeting-Notes.md',
    content: `# Meeting Notes\n\n- **Date**: \n- **Attendees**: \n\n## Agenda\n1. Status updates\n2. Decisions required\n\n## Decisions\n- \n\n## Action Items\n- [ ] Follow up on next milestone\n- [ ] Share summary with stakeholders\n`,
  },
  {
    id: 'weekly',
    kind: 'doc',
    category: 'team',
    icon: BookOpen,
    titleEn: 'Weekly Progress Report',
    titleZh: '团队周报',
    descEn: 'Highlights shipped this week, metrics, blockers, and next week priorities.',
    descZh: '本周核心进展、关键指标、风险阻塞与下周重点计划。',
    filename: 'Weekly-Report.md',
    content: `# Weekly Progress Report\n\n## Highlights This Week\n- \n\n## Risks & Blockers\n- \n\n## Priorities Next Week\n- [ ] \n`,
  },
  {
    id: 'okr',
    kind: 'doc',
    category: 'team',
    icon: Target,
    titleEn: 'Quarterly OKR Alignment',
    titleZh: '季度 OKR 对齐表',
    descEn: 'Objectives, measurable Key Results, confidence scores, and check-ins.',
    descZh: '季度目标 O、可量化关键结果 KR、信心指数与周度复盘记录。',
    filename: 'Quarterly-OKR.md',
    content: `# Quarterly OKRs\n\n## Objective 1\n- **KR 1.1**: \n- **KR 1.2**: \n- **Confidence**: 7/10\n\n## Objective 2\n- **KR 2.1**: \n`,
  },
  {
    id: 'postmortem',
    kind: 'doc',
    category: 'engineering',
    icon: AlertTriangle,
    titleEn: 'Incident Postmortem',
    titleZh: '故障复盘 (Postmortem)',
    descEn: 'Blameless timeline, root cause analysis, impact scope, and corrective actions.',
    descZh: '无指责时间线、根因定位、影响面评估与永久性防护改进项。',
    filename: 'Incident-Postmortem.md',
    content: `# Incident Postmortem\n\n## Summary & Impact\n- **Severity**: P1\n- **Duration**: \n\n## Timeline (UTC)\n- 00:00 Alert triggered\n\n## Root Cause\n- \n\n## Action Items\n- [ ] Add automated regression guard\n`,
  },
  {
    id: 'onboarding',
    kind: 'doc',
    category: 'team',
    icon: Users,
    titleEn: 'New Member Onboarding',
    titleZh: '新人入职指南',
    descEn: 'Day-1 setup checklist, architecture overview, and key team contacts.',
    descZh: '首周环境配置清单、核心系统地图与团队协作规范。',
    filename: 'Onboarding-Handbook.md',
    content: `# Welcome to the Team!\n\n## Day 1 Checklist\n- [ ] Join workspace spaces & channels\n- [ ] Set up local dev environment\n- [ ] Schedule coffee chats with teammates\n`,
  },
  {
    id: 'project-base',
    kind: 'bitable',
    category: 'product',
    icon: Table2,
    titleEn: 'Project Tracker Base',
    titleZh: '项目管理多维表格',
    descEn: 'Pre-wired Kanri Base with Grid, Kanban board, and live status dashboard.',
    descZh: '开箱即用的 Kanri Base，内置表格、看板与进度仪表盘视图。',
    filename: 'Project-Tracker.kbase',
    content: JSON.stringify({ format: 'kanri.bitable.v1', preset: 'project_tracker' }),
  },
]

function makeTemplateFilename(filename: string, kind: 'doc' | 'bitable'): string {
  const stamp = new Date().toISOString().slice(0, 10)
  const suffix = String(new Date().getTime()).slice(-4)
  const ext = kind === 'bitable' ? '.kbase' : '.md'
  const stem = filename.replace(/\.(md|kbase)$/i, '')
  return `${stem}-${stamp}-${suffix}${ext}`
}

export function TemplateCenterView() {
  const { t, i18n } = useTranslation('kanri')
  const navigate = useNavigate()
  const spaces = useSpacesStore((s) => s.spaces)
  const activeSpaceId = useSpacesStore((s) => s.activeSpaceId)
  const setActiveSpaceId = useSpacesStore((s) => s.setActiveSpaceId)
  const [category, setCategory] = useState<string>('all')
  const [busyId, setBusyId] = useState<string | null>(null)
  const [serverTemplates, setServerTemplates] = useState<DocTemplate[]>([])
  const isZh = i18n.language.toLowerCase().startsWith('zh')

  const targetSpaceId = activeSpaceId || spaces[0]?.spaceId || ''

  useEffect(() => {
    if (!targetSpaceId) return
    const controller = new AbortController()
    templatesAPI
      .listSpaceTemplates(targetSpaceId, { signal: controller.signal })
      .then((list) => {
        if (!controller.signal.aborted) setServerTemplates(list)
      })
      .catch(() => {
        // Ignore if user lacks template listing permission on default space
      })
    return () => controller.abort()
  }, [targetSpaceId])

  const handleUseServerTemplate = async (tpl: DocTemplate) => {
    setBusyId(`srv-${tpl.templateId}`)
    try {
      const target = targetSpaceId || (await getPersonalSpace()).spaceId
      const created = await templatesAPI.createNodeFromTemplate(target, {
        templateId: tpl.templateId,
      })
      setActiveSpaceId(target)
      navigate(`/s/${target}/node/${created.nodeId}?mode=edit`)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setBusyId(null)
    }
  }

  const handleCreateFourPackTeamspace = async () => {
    setBusyId('four-pack')
    try {
      const personal = await getPersonalSpace()
      const stamp = new Date().toISOString().slice(0, 10)
      const folder = await nodesAPI.createFolder(personal.spaceId, {
        name: `Teamspace-Kit-${stamp}`,
      })
      await Promise.all([
        nodesAPI.createFile(personal.spaceId, {
          parentId: folder.nodeId,
          name: 'Projects.kbase',
          content: JSON.stringify({ format: 'kanri.bitable.v1', preset: 'projects' }),
          mimeType: 'application/vnd.kanri.bitable+json',
        }),
        nodesAPI.createFile(personal.spaceId, {
          parentId: folder.nodeId,
          name: 'Tasks.kbase',
          content: JSON.stringify({ format: 'kanri.bitable.v1', preset: 'tasks' }),
          mimeType: 'application/vnd.kanri.bitable+json',
        }),
        nodesAPI.createFile(personal.spaceId, {
          parentId: folder.nodeId,
          name: 'Meetings.kbase',
          content: JSON.stringify({ format: 'kanri.bitable.v1', preset: 'meetings' }),
          mimeType: 'application/vnd.kanri.bitable+json',
        }),
        nodesAPI.createFile(personal.spaceId, {
          parentId: folder.nodeId,
          name: 'Team-Handbook.md',
          content: '# Teamspace Handbook\n\n- Projects (`Projects.kbase`)\n- Tasks (`Tasks.kbase`)\n- Meetings (`Meetings.kbase`)\n',
          mimeType: 'text/markdown',
        }),
      ])
      setActiveSpaceId(personal.spaceId)
      toast.success('Created 4-Pack Teamspace Kit (Projects / Tasks / Meetings / Handbook)!')
      navigate(`/s/${personal.spaceId}/node/${folder.nodeId}`)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setBusyId(null)
    }
  }

  const filtered =
    category === 'all'
      ? BUILTIN_TEMPLATES
      : BUILTIN_TEMPLATES.filter((tpl) => tpl.category === category)

  const handleUseTemplate = async (tpl: BuiltinTemplate) => {
    setBusyId(tpl.id)
    try {
      const personal = await getPersonalSpace()
      const created = await nodesAPI.createFile(personal.spaceId, {
        name: makeTemplateFilename(tpl.filename, tpl.kind),
        content: tpl.content,
        mimeType:
          tpl.kind === 'bitable' ? 'application/vnd.kanri.bitable+json' : 'text/markdown',
        changeNote: `Created from template ${tpl.id}`,
      })
      setActiveSpaceId(personal.spaceId)
      navigate(
        tpl.kind === 'bitable'
          ? `/s/${personal.spaceId}/node/${created.nodeId}`
          : `/s/${personal.spaceId}/node/${created.nodeId}?mode=edit`,
      )
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setBusyId(null)
    }
  }

  return (
    <div className="mx-auto w-full max-w-5xl space-y-6 px-4 py-6 sm:px-8" data-testid="template-center-view">
      <div className="border-b pb-4">
        <div className="flex items-center gap-2">
          <LayoutTemplate className="size-6 text-primary" />
          <h1 className="text-2xl font-semibold tracking-tight">{t('feishuTemplates.title')}</h1>
        </div>
        <p className="mt-1 text-sm text-muted-foreground">{t('feishuTemplates.subtitle')}</p>
      </div>

      <div className="rounded-2xl border border-primary/25 bg-primary/5 p-5 flex flex-wrap items-center justify-between gap-4">
        <div className="flex items-start gap-3">
          <span className="flex size-10 shrink-0 items-center justify-center rounded-xl bg-primary/15 text-primary">
            <FolderKanban className="size-5" />
          </span>
          <div>
            <h2 className="text-sm font-semibold">
              {isZh ? '团队空间四件套蓝图 (Projects / Tasks / Meetings / Handbook)' : '4-Pack Teamspace Blueprint (Projects / Tasks / Meetings / Docs)'}
            </h2>
            <p className="mt-0.5 text-xs text-muted-foreground">
              {isZh
                ? '一键在私人区生成预置多维表与知识手册目录，取代手工维护的分散 Excel/Word 台账。'
                : 'Provision Projects, Tasks, Meetings Bases and a Team Handbook folder in one click.'}
            </p>
          </div>
        </div>
        <Button
          type="button"
          size="sm"
          disabled={busyId !== null}
          onClick={() => void handleCreateFourPackTeamspace()}
          data-testid="template-four-pack-btn"
        >
          {busyId === 'four-pack' && <Loader2 className="mr-1.5 size-3.5 animate-spin" />}
          {t('feishuTemplates.useTemplate')}
        </Button>
      </div>

      {serverTemplates.length > 0 && (
        <div className="space-y-3">
          <h2 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
            {isZh ? '空间与全局自定义模板' : 'Workspace Custom Templates'} ({serverTemplates.length})
          </h2>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
            {serverTemplates.map((tpl) => (
              <div
                key={tpl.templateId}
                className="flex flex-col justify-between gap-3 rounded-2xl border bg-card p-4"
              >
                <div>
                  <h3 className="text-sm font-semibold">{tpl.name}</h3>
                  {tpl.description && (
                    <p className="mt-1 line-clamp-2 text-xs text-muted-foreground">{tpl.description}</p>
                  )}
                </div>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={busyId !== null}
                  onClick={() => void handleUseServerTemplate(tpl)}
                  className="w-full"
                >
                  {busyId === `srv-${tpl.templateId}` && <Loader2 className="mr-1.5 size-3.5 animate-spin" />}
                  {t('feishuTemplates.useTemplate')}
                </Button>
              </div>
            ))}
          </div>
        </div>
      )}

      <div className="flex flex-wrap gap-1.5">
        {['all', 'product', 'meetings', 'engineering', 'team'].map((cat) => (
          <button
            key={cat}
            type="button"
            onClick={() => setCategory(cat)}
            className={`rounded-full px-3.5 py-1.5 text-xs font-medium transition-colors ${
              category === cat
                ? 'bg-primary text-primary-foreground'
                : 'bg-muted/70 text-muted-foreground hover:text-foreground'
            }`}
          >
            {t(`feishuTemplates.cat.${cat}`)}
          </button>
        ))}
      </div>

      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
        {filtered.map((tpl) => {
          const Icon = tpl.icon
          const busy = busyId === tpl.id
          return (
            <div
              key={tpl.id}
              data-testid={`template-card-${tpl.id}`}
              className="flex flex-col justify-between gap-4 rounded-2xl border bg-card p-5 transition-all hover:border-primary/45 hover:shadow-xs"
            >
              <div className="space-y-2.5">
                <div className="flex items-center justify-between">
                  <span
                    className={`flex size-9 items-center justify-center rounded-xl ${
                      tpl.kind === 'bitable'
                        ? 'bg-indigo-500/12 text-indigo-600 dark:text-indigo-400'
                        : 'bg-primary/10 text-primary'
                    }`}
                  >
                    <Icon className="size-4.5" />
                  </span>
                  <span className="rounded-full bg-muted px-2 py-0.5 text-[10px] font-semibold uppercase text-muted-foreground">
                    {tpl.kind === 'bitable' ? 'BASE' : 'DOC'}
                  </span>
                </div>
                <h2 className="text-sm font-semibold text-foreground">
                  {isZh ? tpl.titleZh : tpl.titleEn}
                </h2>
                <p className="text-xs leading-relaxed text-muted-foreground">
                  {isZh ? tpl.descZh : tpl.descEn}
                </p>
              </div>
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={busyId !== null}
                onClick={() => void handleUseTemplate(tpl)}
                className="w-full"
              >
                {busy && <Loader2 className="mr-1.5 size-3.5 animate-spin" />}
                {t('feishuTemplates.useTemplate')}
              </Button>
            </div>
          )
        })}
      </div>
    </div>
  )
}
