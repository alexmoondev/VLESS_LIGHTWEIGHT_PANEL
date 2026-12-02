/// <reference types="vite/client" />
import ace from 'ace-builds'
import 'ace-builds/src-noconflict/mode-json'
import 'ace-builds/src-noconflict/theme-dracula'
import 'ace-builds/src-noconflict/theme-tomorrow_night'
import 'ace-builds/src-noconflict/theme-textmate'
import worker from 'ace-builds/src-noconflict/worker-json.js?url'
import { getAppearance } from '../appearance'

ace.config.setModuleUrl('ace/mode/json_worker', worker)

export function editJSON(element: HTMLElement, value: string) {
  return edit(element, value, 'json')
}

export function editHTML(element: HTMLElement, value: string) {
  return edit(element, value, 'html')
}

function edit(element: HTMLElement, value: string, mode: 'json' | 'html') {
  return ace.edit(element, {
    value,
    mode: 'ace/mode/' + mode,
    useWorker: mode === 'json',
    textInputAriaLabel: mode === 'html' ? 'HTML' : 'Xray JSON',
    theme: 'ace/theme/' + getAppearance().editor,
    tabSize: 2,
    useSoftTabs: true,
    showPrintMargin: false,
    wrap: true,
    autoScrollEditorIntoView: true,
  })
}
