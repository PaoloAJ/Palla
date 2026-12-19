import { describe, expect, it } from 'vitest'
import { fitWithin } from './resize'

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
})
