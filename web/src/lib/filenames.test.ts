import { expect, it } from 'vitest'
import { copyNames } from './filenames'

it('strips the last extension and joins with commas', () => {
  expect(copyNames(['IMG_1.JPG', 'a.b.jpg', 'noext'])).toBe('IMG_1, a.b, noext')
})
