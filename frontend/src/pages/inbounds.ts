import { api } from '../api'
import { i18n } from '../i18n'
import { toastError, toastSuccess } from '../toast'
import type { InboundResponse, XrayConfig, XrayInbound } from '../types'
import { $, esc } from '../util'
import type { editJSON } from './ace'

const tr = (key: string) => esc(i18n.t('standalone.' + key))
const fingerprints = ['chrome', 'firefox', 'safari', 'ios', 'android', 'edge', '360', 'qq', 'random', 'randomized']
const modes = ['auto', 'packet-up', 'stream-up', 'stream-one']

export function renderInbounds(container: HTMLElement, nodeId?: string): () => void {
  container.innerHTML = `
    <header class="page-header standalone-toolbar">
      <h1>${esc(i18n.t(nodeId ? 'nodes.remoteInbounds' : 'inbounds.title'))}</h1>
      ${nodeId ? `<a class="btn ghost" href="#/nodes">${esc(i18n.t('nodes.title'))}</a>`
        : `<a class="btn" href="#/inbounds/external">${esc(i18n.t('custom.external'))}</a>`}
    </header>
    <div data-content class="muted">${esc(i18n.t('common.loading'))}</div>`
  const content = $('[data-content]', container)
  let disposed = false
  let editor: ReturnType<typeof editJSON> | undefined
  let editorRequest = 0

  void api.inbounds(nodeId).then((data) => {
    if (!disposed) mount(data)
  }).catch((error: Error) => {
    content.textContent = error.message
  })

  function mount(initial: InboundResponse): void {
    let data = initial
    let selected = 0
    let raw = false
    let pending = false
    content.className = ''
    content.innerHTML = `
      <form class="card standalone-card" novalidate>
        <div class="standalone-toolbar">
          <div class="standalone-actions">
            <button class="btn" type="button" data-mode="form">${tr('form')}</button>
            <button class="btn" type="button" data-mode="json">JSON</button>
          </div>
          <span class="pill" data-core></span>
        </div>
        <div data-form></div>
        <div data-json hidden>
          <textarea class="xray-json" aria-label="Xray JSON" spellcheck="false"></textarea>
        </div>
        <div class="standalone-toolbar">
          <button class="btn primary" type="submit">${tr('save')}</button>
          <span data-message role="status"></span>
        </div>
      </form>`
    const form = $<HTMLFormElement>('form', content)
    const formView = $('[data-form]', form)
    const jsonView = $('[data-json]', form)
    const message = $('[data-message]', form)
    const core = $('[data-core]', form)
    const submit = $<HTMLButtonElement>('[type=submit]', form)

    function showMessage(text: string, failed = false): void {
      message.textContent = text
      message.className = failed ? 'standalone-error' : 'muted'
      if (!text) return
      if (failed) toastError(text)
      else toastSuccess(text)
    }

    function showCore(): void {
      core.textContent = i18n.t('standalone.' + data.core.state)
      core.className = 'pill ' + (data.core.state === 'online' ? 'ok' : 'err')
      core.title = data.core.error || data.core.version
    }

    function showForm(): void {
      const inbound = data.config.inbounds[selected]
      formView.innerHTML = `
        <div class="standalone-toolbar">
          <label class="field"><span>${tr('inbound')}</span><select name="selected" ${inbound ? '' : 'disabled'}>
            ${data.config.inbounds.map((item, i) =>
              `<option value="${i}" ${i === selected ? 'selected' : ''}>${esc(item?.tag || '#'+ (i + 1))}</option>`,
            ).join('')}
          </select></label>
          <div class="standalone-actions">
            <button class="btn" type="button" data-action="add">${tr('newInbound')}</button>
            ${inbound ? `<button class="btn ghost" type="button" data-action="remove">${tr('removeInbound')}</button>` : ''}
          </div>
        </div>
        ${inbound ? fields(inbound, Object.hasOwn(data.profiles, inbound.tag) ? data.profiles[inbound.tag] : undefined) : ''}`
      const select = $<HTMLSelectElement>('[name=selected]', formView)
      select.addEventListener('change', () => {
        readForm()
        selected = Number(select.value)
        showForm()
      })
    }

    function readForm(): void {
      const item = data.config.inbounds[selected]
      if (!formView.querySelector('[name=tag]')) return
      const values = new FormData(form)
      const value = (name: string) => String(values.get(name) ?? '').trim()
      const list = (name: string) => value(name).split(',').map((part) => part.trim()).filter(Boolean)
      const oldTag = item.tag
      item.tag = value('tag')
      item.port = Number(value('port'))
      if (value('listen')) item.listen = value('listen')
      else delete item.listen
      if (item.protocol === 'hysteria') {
        const stream = item.streamSettings ??= {}
        stream.tlsSettings = { ...(stream.tlsSettings as object), serverName: value('sni') }
        return
      }
      item.settings = { ...item.settings, decryption: value('decryption') }
      const stream = item.streamSettings!
      const sni = value('sni')
      const serverNames = list('serverNames')
      const previous = Object.hasOwn(data.profiles, oldTag) ? data.profiles[oldTag]?.sni : ''
      if (sni && serverNames.length === 1 && serverNames[0] === previous && sni !== previous) {
        serverNames[0] = sni
      }
      stream.xhttpSettings = { ...stream.xhttpSettings, path: value('path'), mode: value('mode') }
      if (value('host')) stream.xhttpSettings.host = value('host')
      else delete stream.xhttpSettings.host
      stream.realitySettings = {
        ...stream.realitySettings,
        target: value('target'),
        serverNames,
        privateKey: value('privateKey'),
        shortIds: list('shortIds'),
      }
      delete stream.realitySettings.dest
      if (oldTag !== item.tag) delete data.profiles[oldTag]
      Object.defineProperty(data.profiles, item.tag, {
        value: { sni, fingerprint: value('fingerprint') }, enumerable: true, configurable: true, writable: true,
      })
    }

    function readJSON(): void {
      const text = editor?.getValue() ?? $<HTMLTextAreaElement>('textarea', jsonView).value
      const config = JSON.parse(text) as XrayConfig | null
      if (!config || !Array.isArray(config.inbounds)
        || config.inbounds.some((item) => !item || typeof item.tag !== 'string' || typeof item.protocol !== 'string')) {
        throw new Error(i18n.t('standalone.jsonShape'))
      }
      data.config = config
    }

    function showJSON(): void {
      const seq = ++editorRequest
      jsonView.innerHTML = '<textarea class="xray-json" aria-label="Xray JSON" spellcheck="false"></textarea>'
      const textarea = $<HTMLTextAreaElement>('textarea', jsonView)
      textarea.value = JSON.stringify(data.config, null, 2)
      void import('./ace').then(({ editJSON }) => {
        if (disposed || !raw || seq !== editorRequest) return
        const element = document.createElement('div')
        element.className = 'xray-json'
        element.setAttribute('aria-label', 'Xray JSON')
        textarea.after(element)
        try {
          editor = editJSON(element, textarea.value)
          textarea.hidden = true
        } catch (error) {
          element.remove()
          throw error
        }
      }).catch(() => {
        if (!disposed && raw && seq === editorRequest) showMessage(i18n.t('standalone.editorFailed'), true)
      })
    }

    function showMode(): void {
      formView.hidden = raw
      jsonView.hidden = !raw
      if (raw) showJSON()
      else {
        editorRequest++
        editor?.destroy()
        editor = undefined
        jsonView.replaceChildren()
        showForm()
      }
      for (const button of form.querySelectorAll<HTMLButtonElement>('[data-mode]')) {
        const active = raw === (button.dataset.mode === 'json')
        button.setAttribute('aria-pressed', String(active))
        button.classList.toggle('primary', active)
      }
    }

    form.addEventListener('click', async (event) => {
      if (!(event.target instanceof HTMLElement) || pending) return
      const button = event.target.closest<HTMLButtonElement>('button')
      if (!button || button.type === 'submit') return
      try {
        showMessage('')
        if (button.dataset.mode) {
          const nextRaw = button.dataset.mode === 'json'
          if (raw === nextRaw) return
          if (raw) readJSON()
          else readForm()
          raw = nextRaw
          selected = Math.min(selected, Math.max(0, data.config.inbounds.length - 1))
          showMode()
          return
        }
        if (button.dataset.action === 'generate') {
          button.disabled = true
          try {
            const { private_key, short_id } = await api.realityKeys()
            if (!button.isConnected) return
            $<HTMLInputElement>('[name=privateKey]', formView).value = private_key
            $<HTMLInputElement>('[name=shortIds]', formView).value = short_id
          } finally {
            button.disabled = false
          }
          return
        }
        readForm()
        if (button.dataset.action === 'remove') {
          data.config.inbounds.splice(selected, 1)
          selected = Math.max(0, selected - 1)
        }
        if (button.dataset.action === 'add') {
          button.disabled = true
          pending = true
          submit.disabled = true
          try {
            const keys = await api.realityKeys()
            if (disposed) return
            readForm()
            const tags = new Set(data.config.inbounds.map((item) => item.tag))
            const ports = new Set(data.config.inbounds.map((item) => item.port))
            let n = 1
            while (tags.has('VLESS_XHTTP_REALITY_' + n)) n++
            let port = 443
            while (ports.has(port)) port++
            data.config.inbounds.push({
              tag: 'VLESS_XHTTP_REALITY_' + n, port, protocol: 'vless',
              settings: { decryption: 'none', clients: [] },
              sniffing: { enabled: true, destOverride: ['http', 'tls', 'quic'] },
              streamSettings: {
                network: 'xhttp', security: 'reality',
                xhttpSettings: { path: '/xh-' + keys.short_id.slice(0, 6), mode: 'auto' },
                realitySettings: { target: '127.0.0.1:9443', privateKey: keys.private_key, shortIds: [keys.short_id], serverNames: [] },
              },
            })
            selected = data.config.inbounds.length - 1
          } finally {
            pending = false
            submit.disabled = false
            button.disabled = false
          }
        }
        showForm()
      } catch (error) {
        showMessage((error as Error).message, true)
      }
    })

    form.addEventListener('submit', async (event) => {
      event.preventDefault()
      if (pending) return
      showMessage('')
      pending = true
      submit.disabled = true
      try {
        if (raw) readJSON()
        else readForm()
        data = await api.saveInbounds({ config: data.config, profiles: data.profiles }, nodeId)
        if (disposed) return
        editor?.destroy()
        editor = undefined
        showCore()
        showMode()
        showMessage(i18n.t('standalone.saved'))
      } catch (error) {
        showMessage((error as Error).message, true)
      } finally {
        pending = false
        submit.disabled = false
      }
    })
    showCore()
    showMode()
  }

  return () => {
    disposed = true
    editorRequest++
    editor?.destroy()
  }
}

function fields(inbound: XrayInbound, profile?: { sni: string; fingerprint: string }): string {
  const stream = inbound.streamSettings
  if (inbound.protocol === 'hysteria' && inbound.panelManaged) {
    const tls = stream?.tlsSettings as {serverName?: string} | undefined
    return `<fieldset class="standalone-fields"><legend>Hysteria2 · QUIC / TLS</legend>
      <label class="field">${tr('tag')}<input name="tag" value="${esc(inbound.tag)}"></label>
      <label class="field">${tr('port')} (UDP)<input type="number" name="port" min="1" max="65535" value="${inbound.port}"></label>
      <label class="field">${tr('listen')}<input name="listen" value="${esc(inbound.listen || '')}"></label>
      <label class="field">${tr('sniDomain')}<input name="sni" value="${esc(tls?.serverName || '')}"></label>
    </fieldset>`
  }
  if (inbound.protocol !== 'vless' || stream?.network !== 'xhttp' || stream?.security !== 'reality') {
    return `<p class="muted">${tr('rawOnly')}</p>`
  }
  const xhttp = stream.xhttpSettings
  const reality = stream.realitySettings
  const input = (name: string, label: string, value: string | number = '', attributes = '') =>
    `<label class="field"><span>${label}</span><input name="${name}" value="${esc(String(value))}" spellcheck="false" ${attributes}></label>`
  const select = (name: string, label: string, value: string, options: string[]) =>
    `<label class="field"><span>${label}</span><select name="${name}">${options.map((item) =>
      `<option value="${esc(item)}" ${item === value ? 'selected' : ''}>${esc(item)}</option>`,
    ).join('')}</select></label>`
  return `
    <fieldset class="standalone-fields"><legend>${tr('protocol')} · VLESS</legend>
      ${input('tag', tr('tag'), inbound.tag, 'required')}
      ${input('port', tr('port'), inbound.port, 'type="number" min="1" max="65535" required')}
      ${input('listen', tr('listen'), inbound.listen)}
      ${input('decryption', 'Decryption', inbound.settings?.decryption ?? 'none', 'required')}
    </fieldset>
    <fieldset class="standalone-fields"><legend>${tr('transport')} · XHTTP</legend>
      ${input('path', 'Path', xhttp?.path ?? '/')}
      ${input('host', 'Host', xhttp?.host)}
      ${select('mode', 'Mode', xhttp?.mode ?? 'auto', modes)}
    </fieldset>
    <fieldset class="standalone-fields"><legend>${tr('security')} · REALITY</legend>
      ${input('target', 'Target', reality?.target ?? reality?.dest, 'required')}
      ${input('serverNames', 'Server names', Array.isArray(reality?.serverNames) ? reality.serverNames.join(', ') : '')}
      ${input('sni', tr('sniDomain'), profile?.sni, 'placeholder="sni.example.com"')}
      ${select('fingerprint', 'Fingerprint', profile?.fingerprint ?? 'chrome', fingerprints)}
      ${input('privateKey', 'Private key', reality?.privateKey, 'type="password" autocomplete="off" required')}
      ${input('shortIds', 'Short IDs', Array.isArray(reality?.shortIds) ? reality.shortIds.join(', ') : '', 'required')}
      <div><button class="btn" type="button" data-action="generate">${tr('generate')}</button></div>
    </fieldset>`
}
