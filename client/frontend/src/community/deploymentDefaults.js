export const deploymentDefaultsPath = '/settings/deployment-defaults'
export const deploymentDefaultsTargetPath = target => {
  if (target && target !== 'local') throw new Error('Community 仅支持本机部署默认值')
  return deploymentDefaultsPath
}
export const deploymentDefaultsTargets = async () => []
