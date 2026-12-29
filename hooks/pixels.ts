// The bar's picture. Every pixel stays where it is and glides through one long
// loop of colours; its neighbours are a little ahead or behind, which makes the
// gradient, and a few are further off, which makes the dither.
// Pure: a frame in, colours out.

export type Look = 'active' | 'done' | 'failed'

export type Frame = {
  columns: number
  rows: number
  /** 0 to 1, or null while the end is unknown. */
  value: number | null
  look: Look
  seconds: number
  /** How far the colours have turned to a finished look's own, 0 to 1. */
  turned?: number
  /** 1 whole, 0 gone: pixels fade out one after another. */
  presence?: number
  /** What a fading pixel fades into; absent, it is there or it is not. */
  trough?: string
}

/** One row as runs of one colour; null is the empty track. */
export type Run = { color: string | null; length: number }

type Rgb = readonly [number, number, number]

const rgb = (hex: string): Rgb => {
  const n = parseInt(hex.slice(1), 16)

  return [n >> 16, (n >> 8) & 255, n & 255]
}

// Each stop is near the next in hue: blending far ones would pass through grey.
const LOOP = [
  '#8ffcff', '#36dcff', '#00a8fa', '#0074c8', '#0090b8', '#10bfa6', '#1fce74', '#93dc4c',
  '#f2e14e', '#ffb648', '#ff7d3c', '#ff4a2e', '#dd3350', '#b5307f', '#7d45c4', '#4568ea', '#2aa6fb', '#5cdcff',
].map(rgb)
const MINT = ['#d8ffe4', '#8dffb4', '#35e07f', '#10a862', '#35e07f', '#8dffb4'].map(rgb)
const ALARM = ['#ffd0c4', '#ff8a76', '#f5433c', '#b31b2c', '#f5433c', '#ff8a76'].map(rgb)

/** Seconds a pixel takes through the whole loop. */
const LOOP_SECONDS = 24
const FINISHED_SECONDS = 6
/** How much of the loop the bar shows at once. */
const SPREAD = 0.42
const DISSOLVE = 0.07

export const TROUGH = '#14273b'

const clamp = (n: number) => Math.min(1, Math.max(0, n))
export const ease = (n: number) => clamp(n) ** 2 * (3 - 2 * clamp(n))

const noise = (x: number, y: number): number => {
  let n = Math.imul(x + 17, 374761393) ^ Math.imul(y + 5, 668265263)
  n = Math.imul(n ^ (n >>> 13), 1274126177)

  return ((n ^ (n >>> 16)) >>> 0) / 4294967296
}

const mix = (a: Rgb, b: Rgb, t: number): Rgb =>
  [a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t, a[2] + (b[2] - a[2]) * t]

const hexOf = (color: Rgb) =>
  `#${color.map(part => Math.round(part).toString(16).padStart(2, '0')).join('')}`

const colorAt = (loop: readonly Rgb[], place: number): Rgb => {
  const at = (((place % 1) + 1) % 1) * loop.length
  const from = Math.floor(at)

  return mix(loop[from % loop.length]!, loop[(from + 1) % loop.length]!, at - from)
}

/** Most pixels keep with their column; the rest stand a step away. */
const strayOf = (x: number, y: number): number => {
  const n = noise(x, y + 31)

  return n < 0.5 ? 0 : n < 0.7 ? 0.035 : n < 0.88 ? -0.035 : 0.08
}

export const drawBar = (frame: Frame): Run[][] => {
  const { columns, rows, value, look, seconds, turned = 1, presence = 1 } = frame
  const base = frame.trough === undefined ? undefined : rgb(frame.trough)
  const sweep = 0.4
  const head = value ?? ((seconds * 0.45) % (1 + sweep * 1.5))

  /** 0 empty, 1 full; between them while the edge passes. */
  const fill = (place: number, scatter: number) => {
    if (value !== null && value >= 1) return 1
    if (value !== null && value <= 0) return 0
    const lead = clamp((head - place - scatter * DISSOLVE) / 0.03)
    const trail = value === null ? clamp((place - head + sweep - scatter * DISSOLVE) / 0.06) : 1

    return lead * trail
  }

  return Array.from({ length: rows }, (_, y) => {
    const runs: Run[] = []
    for (let x = 0; x < columns; x++) {
      const place = x / columns
      const left = clamp(presence * 2 - noise(x, y + 67))
      const strength = fill(place, noise(x, y)) * left
      let color: string | null = null
      if (base === undefined ? strength >= 0.5 : strength > 0.02) {
        // Two pixels share a step of the gradient, so equal neighbours join up.
        const step = Math.floor((place * 50)) / 50
        const phase = step * SPREAD + strayOf(x, y)
        let paint = colorAt(LOOP, phase - seconds / LOOP_SECONDS)
        if (look !== 'active') {
          const own = colorAt(look === 'done' ? MINT : ALARM, phase * 2 - seconds / FINISHED_SECONDS)
          paint = mix(paint, own, ease(turned))
        }
        color = hexOf(base === undefined ? paint : mix(base, paint, strength))
      }
      const last = runs[runs.length - 1]
      if (last !== undefined && last.color === color) last.length++
      else runs.push({ color, length: 1 })
    }

    return runs
  })
}
