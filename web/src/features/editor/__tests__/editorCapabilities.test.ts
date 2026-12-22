import {
  resolveAvailableEditModes,
  resolveDefaultEditView,
  resolveStructuredConfigFormat,
  resolveVisualEditorFamily,
  supportsVisualEditing,
} from '@/features/editor/editorCapabilities'
import { isEditableTextFile, isEnvFile } from '@/lib/capabilities'
import { classifyFileTaxonomy } from '@/lib/fileTaxonomy'
import { describe, expect, it } from 'vitest'

describe('editorCapabilities & .env taxonomy', () => {
  it('classifies .env and .env.* variants cleanly as editable structured ENV config', () => {
    for (const name of ['.env', '.env.local', '.env.production', 'service.env']) {
      expect(isEnvFile(name)).toBe(true)
      expect(isEditableTextFile(name)).toBe(true)
      expect(classifyFileTaxonomy(name).category).toBe('data_config')
      expect(classifyFileTaxonomy(name).badge).toBe('ENV')
      expect(resolveVisualEditorFamily(name)).toBe('structured_config')
      expect(resolveStructuredConfigFormat(name)).toBe('env')
    }
  })

  it('routes Markdown, CSV/TSV, structured configs, and ignore rules to visual editing by default', () => {
    expect(resolveVisualEditorFamily('Architecture.md')).toBe('markdown')
    expect(resolveVisualEditorFamily('metrics.csv')).toBe('tabular')
    expect(resolveVisualEditorFamily('export.tsv')).toBe('tabular')
    expect(resolveVisualEditorFamily('config.yaml')).toBe('structured_config')
    expect(resolveVisualEditorFamily('settings.json')).toBe('structured_config')
    expect(resolveVisualEditorFamily('Cargo.toml')).toBe('structured_config')
    expect(resolveVisualEditorFamily('php.ini')).toBe('structured_config')
    expect(resolveVisualEditorFamily('.kanriignore')).toBe('ignore_rules')
    expect(resolveVisualEditorFamily('.gitignore')).toBe('ignore_rules')

    expect(resolveAvailableEditModes('Guide.md')).toEqual(['wysiwyg', 'split', 'markdown'])
    expect(resolveAvailableEditModes('metrics.csv')).toEqual(['wysiwyg', 'split', 'markdown'])
    expect(resolveDefaultEditView('metrics.csv', undefined, 'wysiwyg')).toBe('wysiwyg')
    expect(resolveDefaultEditView('config.yaml', undefined, 'split')).toBe('split')
  })

  it('keeps pure programming code and log files directly in CodeMirror source mode', () => {
    for (const name of ['main.go', 'App.tsx', 'script.py', 'schema.sql', 'server.log', 'fix.patch']) {
      expect(resolveVisualEditorFamily(name)).toBe('none')
      expect(supportsVisualEditing(name)).toBe(false)
      expect(resolveAvailableEditModes(name)).toEqual(['markdown'])
      expect(resolveDefaultEditView(name, undefined, 'wysiwyg')).toBe('markdown')
    }
  })
})
