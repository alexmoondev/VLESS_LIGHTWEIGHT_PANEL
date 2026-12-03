import { i18n } from '../i18n'
import { $, esc } from '../util'

export function photoEditor(row: HTMLElement, value = ''): () => string | undefined {
  const block = $('[data-photo]', row)
  const t = (key: string) => esc(i18n.t('addons.' + key))
  block.innerHTML = `
    <label class="field"><span>${t('photo')}</span><input type="file" accept="image/jpeg,image/png,image/webp,image/gif"></label>
    <div class="addon-photo-preview" hidden>
      <img alt="${t('photoPreview')}">
      <button type="button" class="btn ghost">${t('removePhoto')}</button>
    </div>
    <small data-photo-status role="status"></small>`
  const input = $<HTMLInputElement>('input', block)
  const preview = $('[hidden]', block)
  const image = $<HTMLImageElement>('img', preview)
  const status = $('[data-photo-status]', block)
  let revision = 0

  const update = () => {
    preview.hidden = !value
    if (value) image.src = 'data:image/' + (value.startsWith('iVBOR') ? 'png' : 'jpeg') + ';base64,' + value
    else image.removeAttribute('src')
  }
  update()
  $('button', preview).addEventListener('click', () => {
    revision++
    value = ''
    input.value = ''
    input.setCustomValidity('')
    status.textContent = ''
    update()
  })
  input.addEventListener('change', async () => {
    const file = input.files?.[0]
    if (!file) return
    const request = ++revision
    input.setCustomValidity(i18n.t('addons.photoLoading'))
    status.textContent = i18n.t('addons.photoLoading')
    try {
      if (file.size > 12 * 1024 * 1024) throw Error()
      const bitmap = await createImageBitmap(file)
      try {
        if (Math.max(bitmap.width, bitmap.height) > 20 * Math.min(bitmap.width, bitmap.height)) throw Error()
        const canvas = document.createElement('canvas')
        const scale = Math.min(1, 1280 / Math.max(bitmap.width, bitmap.height))
        canvas.width = Math.max(1, Math.round(scale * bitmap.width))
        canvas.height = Math.max(1, Math.round(scale * bitmap.height))
        const context = canvas.getContext('2d')
        if (!context) throw Error()
        context.fillStyle = '#fff'
        context.fillRect(0, 0, canvas.width, canvas.height)
        context.drawImage(bitmap, 0, 0, canvas.width, canvas.height)
        const encoded = [0.85, 0.7, 0.55, 0.4, 0.25]
          .map((quality) => canvas.toDataURL('image/jpeg', quality).split(',')[1])
          .find((photo) => photo && photo.length * 3 / 4 <= 256 * 1024)
        if (!encoded) throw Error()
        if (request === revision) { value = encoded; update() }
      } finally {
        bitmap.close()
      }
      if (request === revision) status.textContent = ''
    } catch {
      if (request === revision) status.textContent = i18n.t('addons.photoError')
    } finally {
      if (request === revision) {
        input.setCustomValidity('')
        input.value = ''
      }
    }
  })
  return () => value || undefined
}
