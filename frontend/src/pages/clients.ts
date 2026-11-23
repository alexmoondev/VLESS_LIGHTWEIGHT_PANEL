import { i18n } from '../i18n'
import { renderStub } from './stub'

export function renderClients(container: HTMLElement): void {
  renderStub(container, 'clients.title', i18n.t('clients.desc'))
}
