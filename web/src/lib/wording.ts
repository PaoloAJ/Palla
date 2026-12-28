export const photos = (n: number) => (n === 1 ? '1 photo' : `${n} photos`)
export const people = (n: number) => (n === 1 ? '1 person' : `${n} people`)

// Names a few files, and counts the rest once there are too many to read.
export const names = (list: string[]) =>
  list.length <= 3 ? list.join(', ') : `${list.slice(0, 2).join(', ')} and ${list.length - 2} more`
