export interface VisualEditorHandle {
  focus: () => void
  scrollToHeadingIndex?: (index: number) => void
  scrollToColumn?: (colIndex: number) => void
  scrollToLine?: (line: number) => void
  undo?: () => void
  redo?: () => void
}
