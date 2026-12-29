import { expect, test } from 'claude-code/testing'

import { drawBar } from '../hooks/pixels'
import type { Frame } from '../hooks/pixels'

const at = (frame: Partial<Frame>) =>
  drawBar({ columns: 100, rows: 3, value: 0.5, look: 'active', seconds: 1, ...frame })

const filled = (rows: ReturnType<typeof at>) =>
  rows.flat().reduce((sum, run) => sum + (run.color === null ? 0 : run.length), 0)

test('fills as far as the value says', async () => {
  expect(filled(at({ value: 0 }))).toBe(0)
  expect(filled(at({ value: 1 }))).toBe(300)
  const half = filled(at({}))
  expect(half > 110 && half <= 150).toBe(true)
  for (const row of at({ value: 0.3 })) expect(row.reduce((n, run) => n + run.length, 0)).toBe(100)
})

const channels = (color: string) => [1, 3, 5].map(i => parseInt(color.slice(i, i + 2), 16))
const pixels = (frame: Partial<Frame>) =>
  at({ trough: '#14273b', ...frame }).flatMap(row => row.flatMap(run => Array.from({ length: run.length }, () => run.color ?? '#14273b')))
const biggestStep = (a: string[], b: string[]) =>
  Math.max(...a.map((color, i) => Math.max(...channels(color).map((c, j) => Math.abs(c - channels(b[i]!)[j]!)))))

test('each pixel glides in place, never jumping to another colour', async () => {
  for (let s = 0; s < 26; s += 0.1) {
    expect(biggestStep(pixels({ value: 1, seconds: s }), pixels({ value: 1, seconds: s + 0.1 })) <= 20).toBe(true)
  }
  const early = pixels({ value: 1, seconds: 0 })
  const late = pixels({ value: 1, seconds: 6 })
  expect(early.every((color, i) => color !== late[i])).toBe(true)
})

test('finishing and leaving are gradual, and leaving ends empty', async () => {
  for (let t = 0; t < 1; t += 0.11) {
    const turn = (turned: number) => pixels({ value: 1, look: 'done', turned })
    expect(biggestStep(turn(t), turn(t + 0.11)) <= 60).toBe(true)
  }
  expect(new Set(pixels({ value: 1, presence: 0 }))).toEqual(new Set(['#14273b']))
})
