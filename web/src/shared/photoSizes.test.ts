import { describe, expect, it } from 'vitest'
import { fitWithin, photoSrcset } from './photoSizes'

describe('fitWithin', () => {
  it('scales a landscape image to the long edge', () => {
    expect(fitWithin(6000, 4000, 400)).toEqual({ width: 400, height: 267 })
  })
  it('scales a portrait image to the long edge', () => {
    expect(fitWithin(4000, 6000, 1600)).toEqual({ width: 1067, height: 1600 })
  })
  it('never upscales', () => {
    expect(fitWithin(300, 200, 400)).toEqual({ width: 300, height: 200 })
  })
  // A canvas with a zero edge can't be encoded, so a very thin panorama or
  // strip would fail to upload. The short edge never drops below 1px.
  it('keeps at least one pixel on the short edge', () => {
    expect(fitWithin(10000, 10, 400)).toEqual({ width: 400, height: 1 })
    expect(fitWithin(8, 20000, 1600)).toEqual({ width: 1, height: 1600 })
  })
})

describe('photoSrcset', () => {
  it('names each copy with its real width', () => {
    expect(photoSrcset('p1', 6000, 4000, ['s', 't', 'm'])).toBe('/img/p1/s 400w, /img/p1/t 800w, /img/p1/m 1600w')
    expect(photoSrcset('p1', 4000, 6000, ['m', 'l'])).toBe('/img/p1/m 1067w, /img/p1/l 1707w')
  })
  // Browsers keep the first of two equal widths, which would be the more
  // compressed one.
  it('keeps only the largest of copies that are the same width', () => {
    expect(photoSrcset('p1', 1122, 1402, ['m', 'l'])).toBe('/img/p1/l 1122w')
    expect(photoSrcset('p1', 600, 500, ['s', 't', 'm'])).toBe('/img/p1/s 400w, /img/p1/m 600w')
  })
})
