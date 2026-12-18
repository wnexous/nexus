import { javascript } from '@codemirror/lang-javascript'
import { EditorView } from '@codemirror/view'
import { tags as t } from '@lezer/highlight'
import { createTheme } from '@uiw/codemirror-themes'
import CodeMirror from '@uiw/react-codemirror'

// The editor is drawn with the app's own ink and tempera, in its mono.
const theme = createTheme({
  theme: 'dark',
  settings: {
    background: 'var(--ink-0)',
    foreground: 'var(--paper)',
    caret: 'var(--ocre)',
    selection: 'color-mix(in oklch, var(--ocre) 28%, transparent)',
    selectionMatch: 'color-mix(in oklch, var(--ocre) 16%, transparent)',
    lineHighlight: 'transparent',
    gutterBackground: 'var(--ink-0)',
    gutterForeground: 'var(--ink-6)',
    gutterBorder: 'var(--ink-4)',
    fontFamily: 'var(--mono-family)',
  },
  styles: [
    { tag: [t.comment, t.lineComment, t.blockComment], color: 'var(--ink-6)' },
    { tag: [t.keyword, t.operatorKeyword, t.modifier, t.controlKeyword, t.definitionKeyword], color: 'var(--mark-5)' },
    { tag: [t.string, t.special(t.string), t.regexp], color: 'var(--mark-7)' },
    { tag: [t.number, t.bool, t.null, t.atom], color: 'var(--mark-4)' },
    { tag: [t.function(t.variableName), t.function(t.propertyName)], color: 'var(--mark-0)' },
    { tag: [t.typeName, t.className, t.namespace], color: 'var(--mark-2)' },
    { tag: [t.propertyName, t.variableName], color: 'var(--paper)' },
    { tag: [t.punctuation, t.bracket, t.operator], color: 'var(--paper-dim)' },
    { tag: t.invalid, color: 'var(--tijolo)' },
  ],
})

const extensions = (label: string) => [
  javascript({ typescript: true }),
  EditorView.lineWrapping,
  EditorView.contentAttributes.of({ 'aria-label': label }),
  EditorView.theme({ '.cm-content': { fontStretch: '85%' } }),
]

// CodeEditor edits TypeScript.
export default function CodeEditor(props: { label: string; value: string; onChange: (value: string) => void }) {
  return (
    <CodeMirror
      value={props.value}
      onChange={props.onChange}
      extensions={extensions(props.label)}
      theme={theme}
      minHeight="16rem"
      maxHeight="60vh"
      basicSetup={{ foldGutter: false, highlightActiveLine: false }}
      className="overflow-hidden rounded-lg border text-xs"
    />
  )
}
