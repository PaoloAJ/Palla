export const withoutExtension = (filename: string) => filename.replace(/\.[^./]*$/, '')

// Lightroom's "Filename contains" filter matches names without extensions.
export function copyNames(filenames: string[]): string {
  return filenames.map(withoutExtension).join(', ')
}
