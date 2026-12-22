import CodeBlockLowlight from '@tiptap/extension-code-block-lowlight'
import { ReactNodeViewRenderer } from '@tiptap/react'
import { lowlightInstance } from '../../lowlightInstance'
import { CodeBlockNodeView } from './CodeBlockNodeView'

export const KanriCodeBlockExtension = CodeBlockLowlight.extend({
  addNodeView() {
    return ReactNodeViewRenderer(CodeBlockNodeView)
  },
}).configure({
  lowlight: lowlightInstance,
})
