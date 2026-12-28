import { expect, test } from 'vitest'
import { size, storageUsed } from './wording'

test.each([
  [0, 5e9, '0 MB of 5 GB used, with room for about 4,000 more photos'],
  [1, 5e9, '1 MB of 5 GB used, with room for about 4,000 more photos'],
  [3.1e9, 5e9, '3.1 GB of 5 GB used, with room for about 1,500 more photos'],
  [4.98e9, 5e9, '5 GB of 5 GB used, with room for about 16 more photos'],
  [4.9985e9, 5e9, '5 GB of 5 GB used, with room for about 1 more photo'],
  [4.9995e9, 5e9, '5 GB of 5 GB used, with no room for more photos'],
  [6e9, 5e9, '6 GB of 5 GB used, with no room for more photos'],
  [2e9, 0, '2 GB used. Your account has no limit'],
])('storageUsed(%d of %d)', (used, limit, want) => {
  expect(storageUsed({ used, limit })).toBe(want)
})

test.each([
  [1, '1 MB'],
  [420.2e6, '421 MB'],
  [999.5e6, '1 GB'],
  [1.23e9, '1.2 GB'],
])('size(%d)', (bytes, want) => {
  expect(size(bytes)).toBe(want)
})
