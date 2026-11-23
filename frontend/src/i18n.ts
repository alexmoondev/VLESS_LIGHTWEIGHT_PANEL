export type Lang = 'ru' | 'en'

import { ru } from './i18n/ru'
import { en } from './i18n/en'

export type Dict = typeof ru

const dicts: Record<Lang, Dict> = { ru, en }
const storageKey = 'plp_lang'

function detect(): Lang {
  const saved = localStorage.getItem(storageKey)
  if (saved === 'ru' || saved === 'en') return saved
  return navigator.language.toLowerCase().startsWith('ru') ? 'ru' : 'en'
}

class I18n {
  lang: Lang = detect()

  get dict(): Dict {
    return dicts[this.lang]
  }

  t(key: string): string {
    const looksUp = (d: Dict): string | undefined => {
      let node: unknown = d
      for (const part of key.split('.')) {
        if (node && typeof node === 'object' && part in (node as Record<string, unknown>)) {
          node = (node as Record<string, unknown>)[part]
        } else {
          return undefined
        }
      }
      return typeof node === 'string' ? node : undefined
    }
    return looksUp(this.dict) ?? looksUp(dicts.ru) ?? key
  }

  set(lang: Lang): void {
    this.lang = lang
    localStorage.setItem(storageKey, lang)
    document.documentElement.lang = lang
    // Полностью перерисовываем текущую страницу.
    window.dispatchEvent(new Event('i18n:change'))
  }

  toggle(): void {
    this.set(this.lang === 'ru' ? 'en' : 'ru')
  }
}

export const i18n = new I18n()
