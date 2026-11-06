// Public / Community shared: display parts only; never normalize request paths.
const archiveExtensions = ['.tar.gz', '.tar.bz2', '.tar.xz', '.tar.zst', '.tar.lz4', '.tar.lzma', '.tar.br']

export function splitFileName(name) {
  const original = String(name ?? '')
  const lower = original.toLowerCase()
  const compound = archiveExtensions.find(extension => original.length > extension.length && lower.endsWith(extension))
  const index = compound ? original.length - compound.length : original.lastIndexOf('.')
  if (index <= 0 || index === original.length - 1) return { stem: original, extension: '' }
  return { stem: original.slice(0, index), extension: original.slice(index) }
}
