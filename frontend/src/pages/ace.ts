/// <reference types="vite/client" />
import ace from 'ace-builds'
import 'ace-builds/src-noconflict/mode-json'
import 'ace-builds/src-noconflict/theme-tomorrow_night'
import worker from 'ace-builds/src-noconflict/worker-json.js?url'

ace.config.setModuleUrl('ace/mode/json_worker', worker)

export function editJSON(element: HTMLElement, value: string) {
  return ace.edit(element, {
    value,
    mode: 'ace/mode/json',
    theme: 'ace/theme/tomorrow_night',
    tabSize: 2,
    useSoftTabs: true,
    showPrintMargin: false,
    wrap: true,
    autoScrollEditorIntoView: true,
  })
}
