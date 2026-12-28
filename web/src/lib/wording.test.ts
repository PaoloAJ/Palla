import { expect, test } from 'vitest'
import { storageUsed } from './wording'

test.each([
  [0, 5e9, '0 MB of 5 GB used'],
  [1, 5e9, '1 MB of 5 GB used'],
  [420.2e6, 5e9, '421 MB of 5 GB used'],
  [1.23e9, 5e9, '1.2 GB of 5 GB used'],
  [5e9, 5e9, '5 GB of 5 GB used'],
  [2e9, 0, '2 GB used'],
])('storageUsed(%d of %d)', (used, limit, want) => {
  expect(storageUsed({ used, limit })).toBe(want)
})
