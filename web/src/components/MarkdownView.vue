<script setup>
import { computed, createTextVNode, h } from 'vue'

/*
 * Safe, line-based markdown renderer. It never injects raw HTML: every block
 * is rendered through Vue templates and inline formatting becomes text nodes
 * or vetted link/code elements, so untrusted report content cannot execute.
 */

const props = defineProps({
  source: { type: String, default: '' },
})

const Inline = (p) => h(
  'span',
  { class: 'md-view' },
  (p.segs || []).map((s) => {
    if (s.t === 'code') return h('code', { class: 'md-inline-code' }, s.v)
    if (s.t === 'strong') return h('strong', s.v)
    if (s.t === 'link') return h('a', { href: s.href, target: '_blank', rel: 'noopener noreferrer' }, s.v)
    return createTextVNode(String(s.v == null ? '' : s.v))
  }),
)
Inline.props = { segs: { type: Array, default: () => [] } }

function safeHref(url) {
  return /^(https?:\/\/|\/)/i.test(url) ? url : ''
}

function parseInline(text) {
  const out = []
  const re = /(`[^`]+`|\*\*[^*]+\*\*|\[[^\]]+\]\([^\s)]+\))/g
  let last = 0
  let m
  while ((m = re.exec(text))) {
    if (m.index > last) out.push({ t: 'text', v: text.slice(last, m.index) })
    const tok = m[0]
    if (tok.startsWith('`')) {
      out.push({ t: 'code', v: tok.slice(1, -1) })
    } else if (tok.startsWith('**')) {
      out.push({ t: 'strong', v: tok.slice(2, -2) })
    } else {
      const lm = /^\[([^\]]+)\]\(([^)]+)\)$/.exec(tok)
      const href = lm ? safeHref(lm[2]) : ''
      if (lm && href) out.push({ t: 'link', v: lm[1], href })
      else out.push({ t: 'text', v: tok })
    }
    last = m.index + tok.length
  }
  if (last < text.length) out.push({ t: 'text', v: text.slice(last) })
  return out
}

const tableSep = /^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)+\|?\s*$/

function isBlockStart(line, next) {
  return (
    /^#{1,6}\s+/.test(line) ||
    /^```/.test(line.trimStart()) ||
    /^\s*[-*+]\s+/.test(line) ||
    /^\s*\d+[.)]\s+/.test(line) ||
    /^\s*>\s?/.test(line) ||
    /^\s*(-{3,}|\*{3,}|_{3,})\s*$/.test(line) ||
    (line.includes('|') && next !== undefined && tableSep.test(next))
  )
}

function splitRow(row) {
  return row.trim().replace(/^\|/, '').replace(/\|$/, '').split('|').map((c) => c.trim())
}

const blocks = computed(() => {
  const lines = String(props.source == null ? '' : props.source).replace(/\r\n?/g, '\n').split('\n')
  const out = []
  let i = 0
  while (i < lines.length) {
    const line = lines[i]
    if (/^```/.test(line.trimStart())) {
      const buf = []
      i++
      while (i < lines.length && !/^```/.test(lines[i].trimStart())) {
        buf.push(lines[i])
        i++
      }
      i++
      out.push({ type: 'code', text: buf.join('\n') })
      continue
    }
    if (!line.trim()) { i++; continue }
    const h = /^(#{1,6})\s+(.*)$/.exec(line)
    if (h) {
      out.push({ type: 'heading', level: Math.min(6, h[1].length), inline: parseInline(h[2].trim()) })
      i++
      continue
    }
    if (/^\s*(-{3,}|\*{3,}|_{3,})\s*$/.test(line)) {
      out.push({ type: 'hr' })
      i++
      continue
    }
    if (line.includes('|') && i + 1 < lines.length && tableSep.test(lines[i + 1])) {
      const headers = splitRow(line).map(parseInline)
      i += 2
      const rows = []
      while (i < lines.length && lines[i].includes('|') && lines[i].trim()) {
        rows.push(splitRow(lines[i]).map(parseInline))
        i++
      }
      out.push({ type: 'table', headers, rows })
      continue
    }
    if (/^\s*>\s?/.test(line)) {
      const buf = []
      while (i < lines.length && /^\s*>\s?/.test(lines[i])) {
        buf.push(lines[i].replace(/^\s*>\s?/, ''))
        i++
      }
      out.push({ type: 'quote', inline: parseInline(buf.join(' ')) })
      continue
    }
    if (/^\s*[-*+]\s+/.test(line)) {
      const items = []
      while (i < lines.length && /^\s*[-*+]\s+/.test(lines[i])) {
        items.push(parseInline(lines[i].replace(/^\s*[-*+]\s+/, '')))
        i++
      }
      out.push({ type: 'list', ordered: false, items })
      continue
    }
    if (/^\s*\d+[.)]\s+/.test(line)) {
      const items = []
      while (i < lines.length && /^\s*\d+[.)]\s+/.test(lines[i])) {
        items.push(parseInline(lines[i].replace(/^\s*\d+[.)]\s+/, '')))
        i++
      }
      out.push({ type: 'list', ordered: true, items })
      continue
    }
    const buf = [line]
    i++
    while (i < lines.length && lines[i].trim() && !isBlockStart(lines[i], lines[i + 1])) {
      buf.push(lines[i])
      i++
    }
    out.push({ type: 'paragraph', inline: parseInline(buf.join(' ')) })
  }
  return out
})
</script>

<template>
  <div class="md-body">
    <template v-for="(b, bi) in blocks" :key="bi">
      <pre v-if="b.type === 'code'"><code>{{ b.text }}</code></pre>
      <component :is="'h' + b.level" v-else-if="b.type === 'heading'">
        <Inline :segs="b.inline" />
      </component>
      <hr v-else-if="b.type === 'hr'">
      <div v-else-if="b.type === 'table'" class="table-wrap">
        <table>
          <thead>
            <tr>
              <th v-for="(hd, hi) in b.headers" :key="hi"><Inline :segs="hd" /></th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(row, ri) in b.rows" :key="ri">
              <td v-for="(cell, ci) in row" :key="ci"><Inline :segs="cell" /></td>
            </tr>
          </tbody>
        </table>
      </div>
      <blockquote v-else-if="b.type === 'quote'"><Inline :segs="b.inline" /></blockquote>
      <component :is="b.ordered ? 'ol' : 'ul'" v-else-if="b.type === 'list'">
        <li v-for="(item, ii) in b.items" :key="ii"><Inline :segs="item" /></li>
      </component>
      <p v-else><Inline :segs="b.inline" /></p>
    </template>
    <p v-if="!blocks.length" class="muted small">{{ '' }}</p>
  </div>
</template>
