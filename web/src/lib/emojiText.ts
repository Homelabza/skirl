// SPDX-License-Identifier: AGPL-3.0-only

// A tag's emoji as the screen shows it. A few emoji are drawn black by the
// emoji fonts (Apple's, Google's, Twitter's): heavy_check_mark's ✔️ stands
// at 2.7:1 on the dark theme's ground, nearly invisible. Those that have a
// text form, and are marks rather than black things, are shown in it
// (U+FE0E), so they take the colour of the text around them in either
// theme. What the server sends, in a message's JSON and in a push, stays as
// gemoji has it: only the screen changes. e2e/emojiChecks.ts measures the
// pixels.

/** ✔️ heavy_check_mark, ✖️ heavy_multiplication_x, ™️ tm and 〰️ wavy_dash. */
const AS_TEXT = /([\u2714\u2716\u2122\u3030])\uFE0F?(?!\uFE0E)/gu

/** text with those emoji in their text form; anything else as it is. */
export function emojiText(text: string): string {
  return text.replace(AS_TEXT, '$1\uFE0E')
}
