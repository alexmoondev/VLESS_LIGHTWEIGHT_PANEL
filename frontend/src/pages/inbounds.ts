import { i18n } from '../i18n'
import { renderStub } from './stub'

export function renderInbounds(container: HTMLElement): void {
  renderStub(container, 'inbounds.title', i18n.t('inbounds.desc'))
}
