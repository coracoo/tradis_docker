export function createDeploymentPolicyForm(profile = {}, { scopedNAS = false, defaultSuggestions = {} } = {}) {
  const libraryPaths = profile.libraryPaths || {}
  const networkPolicy = profile.networkPolicy || {}
  const identity = scopedNAS ? defaultSuggestions || {} : profile
  return {
    puid: Number.isInteger(identity.puid) ? identity.puid : scopedNAS ? '' : 1000,
    pgid: Number.isInteger(identity.pgid) ? identity.pgid : scopedNAS ? '' : 1000,
    timezone: profile.timezone || 'Asia/Shanghai',
    portStart: profile.portRange?.start ?? 55500,
    portEnd: profile.portRange?.end ?? 56000,
    autoPorts: profile.portRange?.autoAllocate === true,
    allowHost: networkPolicy.allowHost !== false,
    mediaPath: libraryPaths.media || '',
    novelPath: libraryPaths.novel || '',
    comicPath: libraryPaths.comic || '',
    musicPath: libraryPaths.music || '',
    photoPath: libraryPaths.photo || ''
  }
}

export function buildDeploymentPolicyUpdate(form = {}, { includePorts = false, omitEmptyIdentity = false } = {}) {
  const update = {
    timezone: String(form.timezone || '').trim() || 'Asia/Shanghai',
    networkPolicy: { allowHost: form.allowHost !== false },
    libraryPaths: {
      media: normalizeLibraryPaths(form.mediaPath),
      novel: normalizeLibraryPaths(form.novelPath),
      comic: normalizeLibraryPaths(form.comicPath),
      music: normalizeLibraryPaths(form.musicPath),
      photo: normalizeLibraryPaths(form.photoPath)
    }
  }
  for (const key of ['puid', 'pgid']) {
    if (omitEmptyIdentity && (form[key] == null || String(form[key]).trim() === '')) continue
    update[key] = Number(form[key])
  }
  if (includePorts) update.portRange = { start: Number(form.portStart), end: Number(form.portEnd), autoAllocate: form.autoPorts === true }
  return update
}
export function splitLibraryPaths(value = '') {
  return [...new Set(String(value).split(/[;；]/).map(path => path.trim()).filter(Boolean))]
}

export function normalizeLibraryPaths(value = '') {
  return splitLibraryPaths(value).join(';')
}
