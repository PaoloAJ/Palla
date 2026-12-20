import { afterEach, describe, expect, it, vi } from 'vitest'
import { copyText } from './clipboard'

describe('copyText', () => {
  afterEach(() => {
    Reflect.deleteProperty(navigator, 'clipboard')
    Reflect.deleteProperty(document, 'execCommand')
    document.body.innerHTML = ''
  })

  it('uses the clipboard API when the page has it', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    await copyText('hello')
    expect(writeText).toHaveBeenCalledWith('hello')
  })

  it('falls back to a selected textarea on plain-http pages, then puts focus back', async () => {
    let copied = ''
    const execCommand = vi.fn(() => {
      copied = (document.activeElement as HTMLTextAreaElement).value
      return true
    })
    Object.defineProperty(document, 'execCommand', { value: execCommand, configurable: true })
    document.body.innerHTML = '<button>Copy</button>'
    const button = document.querySelector('button') as HTMLButtonElement
    button.focus()
    await copyText('http://palla.local/g/abc')
    expect(execCommand).toHaveBeenCalledWith('copy')
    expect(copied).toBe('http://palla.local/g/abc')
    expect(document.querySelector('textarea')).toBeNull()
    expect(document.activeElement).toBe(button)
  })

  it('rejects when the fallback copy is refused', async () => {
    Object.defineProperty(document, 'execCommand', { value: () => false, configurable: true })
    await expect(copyText('x')).rejects.toThrow()
    expect(document.querySelector('textarea')).toBeNull()
  })
})
