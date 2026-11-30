import reference from '../../../docs/API.md?raw'
import { esc } from '../util'

const inline = (text: string) => esc(text).replace(/`([^`]+)`/g, '<code>$1</code>')

// The reference contains headings, paragraphs, tables and fenced code examples.
export function apiReference(): string {
  const sections = reference.replaceAll('\r\n', '\n').trim().split(/^\x60{3}[^\n]*$/m)
  return sections.map((section, index) => {
    if (index % 2) return '<pre><code>' + esc(section.trim()) + '</code></pre>'
    return section.trim().split(/\n\s*\n/).map((block) => {
      if (block.startsWith('# ')) return ''
      if (block.startsWith('### ')) return '<h4>' + inline(block.slice(4)) + '</h4>'
      if (block.startsWith('## ')) return '<h3>' + inline(block.slice(3)) + '</h3>'
      if (!block.startsWith('|')) return '<p>' + inline(block) + '</p>'
      const [header, , ...rows] = block.split('\n')
      const row = (line: string, tag: 'th' | 'td') => '<tr>' +
        line.slice(1, -1).split('|').map(cell => `<${tag}>${inline(cell.trim())}</${tag}>`).join('') + '</tr>'
      return '<div class="api-table"><table><thead>' + row(header, 'th') +
        '</thead><tbody>' + rows.map(line => row(line, 'td')).join('') + '</tbody></table></div>'
    }).join('')
  }).join('')
}
