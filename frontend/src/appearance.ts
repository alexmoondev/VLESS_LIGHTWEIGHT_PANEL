export const colorModes = ['dark', 'light'] as const
export const palettes = ['amber', 'blue', 'green', 'violet', 'rose', 'cyan'] as const
export const editorThemes = [
  'dracula',
  'tomorrow_night',
  'textmate',
  'monokai',
  'one_dark',
  'cobalt',
  'solarized_dark',
  'solarized_light',
  'github_dark',
  'nord_dark',
  'gruvbox',
] as const

type Appearance = {
  mode: typeof colorModes[number]
  palette: typeof palettes[number]
  editor: typeof editorThemes[number]
  bgImage: string
  bgDim: number
  bgColor: string
}

const storageKey = 'ezx-appearance'
const defaultAppearance: Appearance = { mode: 'dark', palette: 'amber', editor: 'dracula', bgImage: '', bgDim: 0.35, bgColor: '#000000' }

function backgroundColor(value: unknown): string {
  return typeof value === 'string' && /^#[0-9a-f]{6}$/i.test(value) ? value : defaultAppearance.bgColor
}

function option<T extends string>(choices: readonly T[], value: unknown): T {
  return choices.find((choice) => choice === value) ?? choices[0]
}

export function getAppearance(): Appearance {
  let saved: Partial<Appearance> | null = null
  try { saved = JSON.parse(localStorage.getItem(storageKey) ?? 'null') }
  catch { /* use the default preferences */ }
  return {
    mode: option(colorModes, saved?.mode),
    palette: option(palettes, saved?.palette),
    editor: option(editorThemes, saved?.editor),
    bgImage: typeof saved?.bgImage === 'string' ? saved.bgImage : '',
    bgDim: typeof saved?.bgDim === 'number' ? Math.min(Math.max(saved.bgDim, 0), 0.9) : defaultAppearance.bgDim,
    bgColor: backgroundColor(saved?.bgColor),
  }
}

function applyAppearance(appearance: Appearance): void {
  const { dataset, style } = document.documentElement
  dataset.colorMode = appearance.mode
  dataset.palette = appearance.palette
  style.setProperty('--shell-image', appearance.bgImage ? `url("${appearance.bgImage}")` : 'none')
  style.setProperty('--shell-overlay', appearance.bgImage
    ? `color-mix(in srgb, ${appearance.bgColor} ${appearance.bgDim * 100}%, transparent)`
    : 'transparent')
}

export function setAppearancePreference(field: keyof Appearance, value: string | number): void {
  const appearance = getAppearance()
  switch (field) {
    case 'mode': appearance.mode = option(colorModes, value); break
    case 'palette': appearance.palette = option(palettes, value); break
    case 'editor': appearance.editor = option(editorThemes, value); break
    case 'bgImage': appearance.bgImage = typeof value === 'string' ? value : ''; break
    case 'bgDim': appearance.bgDim = Math.min(Math.max(Number(value) || 0, 0), 0.9); break
    case 'bgColor': appearance.bgColor = backgroundColor(value); break
  }
  try {
    localStorage.setItem(storageKey, JSON.stringify(appearance))
  } catch {
    // Картинка может не влезть в квоту localStorage — фон просто не сохранится.
  }
  applyAppearance(appearance)
}

applyAppearance(getAppearance())
