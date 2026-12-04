// 与后端 service.NormalizeSpec 保持一致: 清理粘贴带入的不可见字符, 全角转半角, 合并空白
export function normalizeCron (spec) {
  let out = ''
  for (const ch of String(spec || '')) {
    const c = ch.codePointAt(0)
    if (c === 0x200B || c === 0x200C || c === 0x200D || c === 0x2060 || c === 0xFEFF) {
      continue
    }
    if (c >= 0xFF01 && c <= 0xFF5E) {
      out += String.fromCodePoint(c - 0xFEE0)
    } else if (/\s/.test(ch)) {
      out += ' '
    } else {
      out += ch
    }
  }
  return out.trim().split(/ +/).filter(Boolean).join(' ')
}

// 是否正好 6 段(秒 分 时 日 月 周)
export function hasSixFields (spec) {
  const s = normalizeCron(spec)
  return s !== '' && s.split(' ').length === 6
}
