<script lang="ts">
import { defineComponent, h, type VNodeChild } from 'vue'
import { useI18n } from 'vue-i18n'
import { marked, type MarkedToken, type Token, type Tokens } from 'marked'
import { useClipboard } from '@/composables/useClipboard'
import Icon from '@/components/icons/Icon.vue'

// Only create a small set of local elements. In particular, never mount model
// HTML, load external media or let a reply create actionable links or forms.
export default defineComponent({
  name: 'ChatReply',
  props: { text: { type: String, required: true } },
  setup(props) {
    const { t } = useI18n()
    const { copyToClipboard } = useClipboard()

    function children(tokens: Token[]): VNodeChild[] {
      // The built-in lexer is used without any custom tokens.
      return (tokens as MarkedToken[]).map(render)
    }

    function row(cells: Tokens.TableCell[]) {
      return h('tr', cells.map(cell => h(cell.header ? 'th' : 'td', children(cell.tokens))))
    }

    function render(token: MarkedToken): VNodeChild {
      switch (token.type) {
        case 'space': return null
        case 'def': return h('p', { class: 'wb-reference' }, token.raw.trimEnd())
        case 'br': case 'hr': return h(token.type)
        case 'paragraph': return h('p', children(token.tokens))
        case 'text': return token.tokens ? children(token.tokens) : token.text
        case 'escape': return token.text
        case 'heading': return h('h3', children(token.tokens))
        case 'em': case 'strong': case 'del': case 'blockquote':
          return h(token.type, children(token.tokens))
        case 'codespan': return h('code', token.text)
        case 'code':
          return h('div', { class: 'wb-snippet' }, [
            h('div', { class: 'wb-between' }, [
              h('span', token.lang?.split(/\s/)[0] ?? ''),
              h('button', {
                class: 'wb-btn', type: 'button', onClick: () => copyToClipboard(token.text)
              }, [h(Icon, { name: 'copy', size: 'sm' }), t('workbench.copyCode')])
            ]),
            h('pre', { tabindex: 0 }, [h('code', token.text)])
          ])
        case 'table':
          return h('div', { class: 'wb-table-scroll', tabindex: 0 }, [
            h('table', [h('thead', [row(token.header)]), h('tbody', token.rows.map(row))])
          ])
        case 'list':
          return h(token.ordered ? 'ol' : 'ul', token.ordered ? { start: token.start } : {},
            token.items.map(item => h('li', children(item.tokens))))
        case 'checkbox': return token.checked ? '☑ ' : '☐ '
        default: return token.raw
      }
    }

    return () => {
      let body: VNodeChild[]
      try {
        body = children(marked.lexer(props.text, { gfm: true, breaks: true }))
        // Preserve unformatted whitespace if the lexer returns no visible tokens.
        if (!body.some(Boolean)) body = [props.text]
      } catch {
        body = [props.text]
      }
      return h('div', { class: 'wb-prose wb-reply', 'data-message': 'assistant' }, body)
    }
  }
})
</script>

<style scoped>
.wb-reply {
  min-width: 0;
  overflow-wrap: anywhere;
}
.wb-reply > * + *, .wb-reply blockquote > * + * { margin-top: .8em; }
.wb-reply h3 { font-size: 1.1em; line-height: 1.45; }
.wb-reference { color: var(--muted); font-size: .92em; }
.wb-reply blockquote { padding-inline-start: 1em; border-inline-start: 3px solid var(--accent); color: var(--muted); }
.wb-reply ul, .wb-reply ol { padding-inline-start: 1.6em; }
.wb-reply ul { list-style: disc; }
.wb-reply ol { list-style: decimal; }
.wb-reply li + li { margin-top: .25em; }
.wb-reply hr { border-color: var(--line); }
.wb-reply code { font: .9em/1.65 ui-monospace, Consolas, monospace; }
.wb-reply :not(pre) > code { background: var(--wash); border-radius: 5px; padding: .16em .36em; }
.wb-snippet, .wb-table-scroll {
  border: 1px solid var(--line);
  border-radius: 13px;
  max-width: 100%;
}
.wb-snippet { background: var(--wash); }
.wb-snippet > .wb-between { padding: 4px 8px 4px 16px; color: var(--muted); font-size: 12px; }
.wb-snippet pre { border-top: 1px solid var(--line); overflow-x: auto; padding: 12px 16px; white-space: pre; }
.wb-table-scroll { overflow-x: auto; }
.wb-reply table { width: 100%; font-size: .93em; text-align: start; }
.wb-reply :is(th,td) { padding: 7px 12px; text-align: start; min-width: 6em; vertical-align: top; }
.wb-reply th { background: var(--wash); }
.wb-reply td { border-top: 1px solid var(--line); }
</style>
