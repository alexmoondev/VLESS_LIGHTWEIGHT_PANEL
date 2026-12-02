// Всплывающие уведомления о действиях в правом нижнем углу.

export type ToastKind = 'success' | 'error' | 'info'

let container: HTMLElement | null = null

function getContainer(): HTMLElement {
  if (!container) {
    container = document.createElement('div')
    container.className = 'toast-container'
    container.setAttribute('role', 'status')
    container.setAttribute('aria-live', 'polite')
    document.body.appendChild(container)
  }
  return container
}

export function toast(message: string, kind: ToastKind = 'info', timeout = 4500): void {
  const item = document.createElement('div')
  item.className = `toast ${kind}`
  item.textContent = message
  getContainer().appendChild(item)
  const hide = () => {
    item.classList.add('leaving')
    setTimeout(() => item.remove(), 300)
  }
  item.addEventListener('click', hide)
  setTimeout(hide, timeout)
}

export const toastSuccess = (message: string): void => toast(message, 'success')
export const toastError = (message: string): void => toast(message, 'error')
