export const colorModes = ['dark', 'light'] as const
export const palettes = ['amber', 'blue', 'green'] as const
export const editorThemes = ['dracula', 'tomorrow_night', 'textmate'] as const

type Appearance = {
  mode: typeof colorModes[number]
  palette: typeof palettes[number]
  editor: typeof editorThemes[number]
}

const storageKey = 'ezx-appearance'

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
  }
}

function applyAppearance(appearance: Appearance): void {
  const { dataset } = document.documentElement
  dataset.colorMode = appearance.mode
  dataset.palette = appearance.palette
}

export function setAppearancePreference(field: keyof Appearance, value: string): void {
  const appearance = getAppearance()
  switch (field) {
    case 'mode': appearance.mode = option(colorModes, value); break
    case 'palette': appearance.palette = option(palettes, value); break
    case 'editor': appearance.editor = option(editorThemes, value); break
  }
  localStorage.setItem(storageKey, JSON.stringify(appearance))
  applyAppearance(appearance)
}

applyAppearance(getAppearance())
