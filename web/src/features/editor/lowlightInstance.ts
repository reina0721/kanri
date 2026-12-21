import { common, createLowlight } from 'lowlight'
import { syntaxHighlightLanguages } from '../preview/syntaxHighlightLanguages'

export const lowlightInstance = createLowlight({
  ...common,
  ...syntaxHighlightLanguages,
})
