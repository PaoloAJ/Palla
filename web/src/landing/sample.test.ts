import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { mountSample } from './sample'

const heart = (name: string, on: boolean) => `<button type="button" data-name="${name}" aria-pressed="${on}"></button>`
const $ = (s: string) => document.querySelector<HTMLElement>(s)!
const press = (name: string) => $(`[data-name="${name}"]`).click()
const listed = () => [...document.querySelectorAll<HTMLElement>('#picked li')].filter((li) => !li.hidden).map((li) => li.textContent)

beforeEach(() => {
  document.body.innerHTML = `
    <section class="sample"><p id="favorites">Favorites (1)</p>
      ${heart('A1.jpg', true)}${heart('A2.jpg', false)}${heart('A3.jpg', false)}</section>
    <span id="picked-count">1 photo</span>
    <ul id="picked"><li>A1.jpg</li><li hidden>A2.jpg</li><li hidden>A3.jpg</li></ul>
    <p id="picked-none" hidden></p>
    <button type="button" id="copy">Copy filenames</button><span id="copy-status"></span>`
  mountSample()
})
afterEach(() => {
  Reflect.deleteProperty(navigator, 'clipboard')
})

test('the filenames follow the hearts, in gallery order', () => {
  press('A3.jpg')
  press('A2.jpg')
  expect($('[data-name="A3.jpg"]').getAttribute('aria-pressed')).toBe('true')
  expect(listed()).toEqual(['A1.jpg', 'A2.jpg', 'A3.jpg'])
  expect($('#favorites').textContent).toBe('Favorites (3)')
  expect($('#picked-count').textContent).toBe('3 photos')
  press('A1.jpg')
  press('A2.jpg')
  expect(listed()).toEqual(['A3.jpg'])
  expect($('#picked-count').textContent).toBe('1 photo')
})

test('with nothing picked, says so and has nothing to copy', () => {
  press('A1.jpg')
  expect(listed()).toEqual([])
  expect($('#picked-none').hidden).toBe(false)
  expect($('#copy').hidden).toBe(true)
  press('A1.jpg')
  expect($('#picked-none').hidden).toBe(true)
  expect($('#copy').hidden).toBe(false)
})

test('copies the names the way the app does, and the note goes when the picks change', async () => {
  const writeText = vi.fn().mockResolvedValue(undefined)
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
  press('A3.jpg')
  $('#copy').click()
  await vi.waitFor(() => expect($('#copy-status').textContent).toBe('Copied.'))
  expect(writeText).toHaveBeenCalledWith('A1, A3')
  press('A2.jpg')
  expect($('#copy-status').textContent).toBe('')
})
