let name = 'EZ-X'

export function panelName(): string {
  return name
}

export function setPanelName(value: string): void {
  name = value
  document.title = name
  for (const element of document.querySelectorAll('[data-panel-brand]')) {
    element.textContent = name
  }
}
