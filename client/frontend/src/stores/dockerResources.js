import { computed, reactive, onScopeDispose } from 'vue'
import { defineStore } from 'pinia'
import { images, containers, volumes, networks, compose } from '@edition/api'
import { currentEnvironmentId } from '@edition/current-environment'
import { applyEnvironmentHeaders } from '@edition/request-environment'
import { attachReadMetadata, readMetadataOf, combineReadMetadata } from '@/utils/readMetadata.js'

const DEFAULT_TTL = 15000
const COMPOSE_TTL = 8000
const CONTAINERS_TTL = 2000
const IMAGE_PENDING_MAX_ATTEMPTS = 8

function createResource(initialData) {
  return {
    data: cloneResourceData(initialData),
    initialData: cloneResourceData(initialData),
    environmentId: '',
    loaded: false,
    updatedAt: 0,
    generation: 0,
    environmentGeneration: 0,
    loading: false,
    refreshing: false,
    readMeta: null,
    error: null
  }
}

function cloneResourceData(value) {
  return JSON.parse(JSON.stringify(value))
}

function containerName(container) {
  return (container.Names?.[0] || '').replace(/^\//, '') || container.Id?.substring(0, 12) || '未命名'
}

function composeContainerItem(container, containerRemarks = {}) {
  const labels = container.Labels || container.Config?.Labels || {}
  return {
    Id: container.Id,
    Names: container.Names || [`/${containerName(container)}`],
    State: container.State || 'unknown',
    Status: container.Status || '',
    HealthStatus: container.HealthStatus || container.healthStatus || '',
    RunningTime: container.RunningTime || container.runningTime || '',
    Image: container.Image || '-',
    Created: container.Created,
    remark: containerRemarks[containerName(container)] ?? container.remark ?? '',
    Ports: container.Ports || [],
    UpdateAvailable: Boolean(container.UpdateAvailable ?? container.updateAvailable),
    updateAvailable: Boolean(container.UpdateAvailable ?? container.updateAvailable),
    _name: containerName(container),
    _service: labels['com.docker.compose.service'] || '',
    _cpu: '0%',
    _memory: '0 MB'
  }
}

function isVisibleComposeProject(project) {
  const name = String(project?.name || '').trim()
  return !name.startsWith('.')
}

export function buildComposeProjects(composeList = [], allContainers = [], containerRemarks = {}) {
  const containersByProject = new Map()
  const projects = []

  for (const container of allContainers || []) {
    const labels = container.Labels || container.Config?.Labels || {}
    const projectName = labels['com.docker.compose.project']
    if (!projectName) continue
    if (!containersByProject.has(projectName)) {
      containersByProject.set(projectName, [])
    }
    containersByProject.get(projectName).push(composeContainerItem(container, containerRemarks))
  }

  for (const project of composeList || []) {
    if (!isVisibleComposeProject(project)) continue
    const composeProjectName = project.composeProjectName || project.name
    projects.push({
      ...project,
      containers: containersByProject.get(composeProjectName) || [],
      type: 'compose'
    })
  }

  for (const container of allContainers || []) {
    const labels = container.Labels || container.Config?.Labels || {}
    if (labels['com.docker.compose.project']) continue
    const name = containerName(container)
    projects.push({
      name,
      type: 'container',
      containers: [composeContainerItem(container, containerRemarks)],
      path: '-',
      createTime: container.Created,
      isSelf: container.isSelf || false,
      remark: containerRemarks[name] ?? container.remark ?? '',
      _container: container
    })
  }

  return projects
}

export const useDockerResourcesStore = defineStore('dockerResources', () => {
  const resources = reactive({
    containers: createResource([]),
    images: createResource({ images: [], containers: [] }),
    volumes: createResource({ Volumes: [], Warnings: [] }),
    networks: createResource([]),
    composeProjects: createResource([])
  })

  const inFlight = new Map()
  const inFlightGenerations = new Map()
  const pendingForcedFetch = new Map()
  const pendingReads = new Map()
  let disposed = false
  function stopPendingRead(key) {
    clearTimeout(pendingReads.get(key)?.timer)
    pendingReads.delete(key)
  }
  onScopeDispose(() => { disposed = true; for (const key of pendingReads.keys()) stopPendingRead(key) })
  function schedulePendingRead(key, fetcher, environmentId, generation) {
    if (disposed) return
    const requestKey = `${environmentId}:${key}`
    const prior = pendingReads.get(requestKey)
    if (prior?.timer) return
    const attempts = (prior?.attempts || 0) + 1
    if (attempts > IMAGE_PENDING_MAX_ATTEMPTS) { stopPendingRead(requestKey); return }
    const entry = { attempts, timer: null }
    entry.timer = setTimeout(() => {
      entry.timer = null
      const resource = resources[key]
      if (resource.environmentId !== environmentId || resource.generation !== generation) { stopPendingRead(requestKey); return }
      if (!inFlight.has(requestKey)) {
        void runFetch(key, fetcher, environmentId, false).catch(error => {
          if (error?.code !== 'DOCKER_INVENTORY_PENDING') stopPendingRead(requestKey)
        })
      }
    }, Math.min(1500 * 2 ** (attempts - 1), 15000))
    pendingReads.set(requestKey, entry)
  }

  async function loadResource(key, fetcher, options = {}) {
    const resource = resources[key]
    const environmentId = options.environmentId || currentEnvironmentId()
    const requestKey = `${environmentId}:${key}`
    const ttl = options.ttl ?? DEFAULT_TTL
    const now = Date.now()

    if (resource.environmentId !== environmentId) {
      resource.data = cloneResourceData(resource.initialData)
      resource.loaded = false
      resource.updatedAt = 0
      resource.loading = false
      resource.refreshing = false
      resource.error = null
      resource.readMeta = null
      resource.environmentId = environmentId
      resource.generation++
      resource.environmentGeneration++
    }

    const queued = pendingForcedFetch.get(requestKey)
    const force = !!options.force || (inFlight.has(requestKey) && inFlightGenerations.get(requestKey) !== resource.generation) || (queued && queued.generation !== resource.generation)

    if (queued) {
      if (force) return queueForcedFetch(key, fetcher, environmentId)
      return resource.loaded && !options.fresh ? resource.data : queued.promise
    }

    if (!force && resource.loaded) {
      if (now - resource.updatedAt < ttl) {
        return resource.data
      }
      if (!options.fresh) {
        if (!inFlight.has(requestKey)) {
          void runFetch(key, fetcher, environmentId, false).catch(() => {})
        }
        return resource.data
      }
    }

    if (inFlight.has(requestKey)) {
      if (force) {
        return queueForcedFetch(key, fetcher, environmentId)
      }
      return inFlight.get(requestKey)
    }
    return runFetch(key, fetcher, environmentId, force)
  }

  function queueForcedFetch(key, fetcher, environmentId) {
    const resource = resources[key]
    const requestKey = `${environmentId}:${key}`
    const queued = pendingForcedFetch.get(requestKey)
    if (queued) {
      queued.generation = resource.generation
      queued.fetcher = fetcher
      return queued.promise
    }
    const entry = { generation: resource.generation, fetcher, promise: null }
    const current = () => resource.environmentId === environmentId && resource.generation === entry.generation
    entry.promise = (inFlight.get(requestKey) || Promise.resolve())
      .catch(() => undefined)
      .then(async () => {
        let result = resource.data
        while (current()) {
          const generation = entry.generation
          try {
            result = await runFetch(key, entry.fetcher, environmentId, true)
          } catch (error) {
            if (generation === entry.generation || !current()) throw error
          }
          // A later explicit force may target a newer mutation generation.
          if (generation === entry.generation) break
        }
        return result
      })
      .finally(() => {
        if (pendingForcedFetch.get(requestKey) === entry) pendingForcedFetch.delete(requestKey)
      })
    pendingForcedFetch.set(requestKey, entry)
    return entry.promise
  }

  async function runFetch(key, fetcher, environmentId, forceRead = false) {
    const resource = resources[key]
    const requestKey = `${environmentId}:${key}`
    const generation = resource.generation
    if (forceRead) stopPendingRead(requestKey)
    if (resource.environmentId === environmentId) {
      resource.loading = !resource.loaded
      resource.refreshing = resource.loaded
      resource.error = null
    }

    const promise = Promise.resolve()
      .then(() => fetcher(environmentId, forceRead))
      .then((data) => {
        if (resource.environmentId === environmentId && resource.generation === generation) {
          const readMeta = readMetadataOf(data)
          resource.data = data
          resource.readMeta = readMeta
          resource.loaded = true
          resource.updatedAt = Date.now()
          if (readMeta?.pending === true && key === 'images') {
            schedulePendingRead(key, fetcher, environmentId, generation)
          } else if (typeof readMeta?.pending === 'boolean' && key === 'images') {
            stopPendingRead(requestKey)
          } else if (!forceRead && readMeta?.stale && (key === 'images' || key === 'composeProjects')) {
            void queueForcedFetch(key, fetcher, environmentId).catch(() => {})
          }
        }
        return data
      })
      .catch((error) => {
        if (resource.environmentId === environmentId && resource.generation === generation) {
          resource.error = error
          if (key === 'images' && error?.code === 'DOCKER_INVENTORY_PENDING') schedulePendingRead(key, fetcher, environmentId, generation)
          if (resource.loaded) resource.readMeta = { ...(resource.readMeta || {}), stale: true, partial: true }
        }
        throw error
      })
      .finally(() => {
        if (resource.environmentId === environmentId && resource.generation === generation) {
          resource.loading = false
          resource.refreshing = false
        }
        if (inFlight.get(requestKey) === promise) {
          inFlight.delete(requestKey)
          inFlightGenerations.delete(requestKey)
        }
      })

    inFlight.set(requestKey, promise)
    inFlightGenerations.set(requestKey, generation)
    return promise
  }

  function invalidate(key) {
    if (resources[key]) {
      stopPendingRead(`${resources[key].environmentId}:${key}`)
      resources[key].updatedAt = 0
      resources[key].generation++
    }
    if (key === 'images' || key === 'composeProjects') invalidate('containers')
  }

  function invalidateAll() {
    Object.keys(resources).forEach(invalidate)
  }

  function loadImages(options = {}) {
    return loadResource('images', async (environmentId, forceRead) => {
      const [imageList, containerList] = await Promise.all([
        images.list({ ...readOptions('/images', environmentId), force: forceRead }),
        loadContainers(environmentId, forceRead)
      ])
      return attachReadMetadata({
        images: imageList || [],
        containers: containerList || []
      }, combineReadMetadata(readMetadataOf(imageList), resources.containers.readMeta))
    }, { ttl: DEFAULT_TTL, ...options })
  }

  function readOptions(path, environmentId) {
    return { headers: applyEnvironmentHeaders(path, 'GET', {}, environmentId) }
  }

  function loadContainers(environmentId, force = false) {
    return loadResource('containers', async () => {
      const [list, remarks] = await Promise.all([
        containers.list({ all: true, brief: true }, readOptions('/containers', environmentId)),
        environmentId === 'local' ? compose.listContainerRemarks(readOptions('/compose/container-remarks', environmentId)) : Promise.resolve({})
      ])
      return attachReadMetadata((list || []).map(container => ({
        ...container,
        remark: remarks?.[containerName(container)] || ''
      })), readMetadataOf(list))
    }, {
      ttl: CONTAINERS_TTL, fresh: true, force, environmentId
    })
  }

  function loadContainerList(options = {}) {
    return loadContainers(options.environmentId || currentEnvironmentId(), !!options.force)
  }

  function loadVolumes(options = {}) {
    return loadResource('volumes', (environmentId) => volumes.list(readOptions('/volumes', environmentId)), { ttl: DEFAULT_TTL, ...options })
  }

  function loadNetworks(options = {}) {
    return loadResource('networks', (environmentId) => networks.list({ brief: true }, readOptions('/networks', environmentId)), { ttl: DEFAULT_TTL, ...options })
  }

  function loadComposeProjects(options = {}) {
    return loadResource('composeProjects', async (environmentId, force) => {
      const [composeList, allContainers] = await Promise.all([
        compose.list(force ? { force: '1', _: Date.now().toString() } : {}, readOptions('/compose/list', environmentId)),
        loadContainers(environmentId, force)
      ])
      return attachReadMetadata(
        buildComposeProjects(composeList || [], allContainers || []),
        combineReadMetadata(readMetadataOf(composeList), resources.containers.readMeta)
      )
    }, { ttl: COMPOSE_TTL, ...options })
  }

  function remarkScope(key, environmentId) {
    const resource = resources[key]
    // Display invalidation during a pending PUT must not discard its eventual
    // acknowledgement; only leaving this environment invalidates the write scope.
    const generation = resource.environmentGeneration
    return () => !disposed && resource.environmentId === environmentId && resource.environmentGeneration === generation
  }

  function publishRemark(key, update) {
    const resource = resources[key]
    stopPendingRead(`${resource.environmentId}:${key}`)
    resource.generation++
    resource.updatedAt = 0
    resource.loading = false
    resource.refreshing = false
    resource.data = attachReadMetadata(resource.data.map(update), resource.readMeta)
  }

  async function saveContainerRemark(name, value, options = {}) {
    const environmentId = options.environmentId || currentEnvironmentId()
    const remark = String(value || '').trim()
    const currentContainers = remarkScope('containers', environmentId)
    const currentProjects = remarkScope('composeProjects', environmentId)
    const result = await compose.updateContainerRemark(name, { remark }, { ...options, environmentId })
    const updateContainer = container => containerName(container) === name ? { ...container, remark } : container
    if (currentContainers()) publishRemark('containers', updateContainer)
    if (currentProjects()) publishRemark('composeProjects', project => ({
      ...project,
      ...(project.type === 'container' && project.name === name ? { remark } : {}),
      containers: (project.containers || []).map(updateContainer),
      ...(project._container ? { _container: updateContainer(project._container) } : {})
    }))
    return result
  }

  async function saveComposeProjectRemark(name, value, options = {}) {
    const environmentId = options.environmentId || currentEnvironmentId()
    const remark = String(value || '').trim()
    const current = remarkScope('composeProjects', environmentId)
    const result = await compose.updateMetadata(name, { remark }, { ...options, environmentId })
    if (current()) publishRemark('composeProjects', project => project.type !== 'container' && project.name === name
      ? { ...project, remark } : project)
    return result
  }

  return {
    resources,
    containerList: computed(() => resources.containers.data || []),
    loadContainerList,
    imageList: computed(() => resources.images.data.images || []),
    imageContainerList: computed(() => resources.images.data.containers || []),
    volumeList: computed(() => resources.volumes.data?.Volumes || []),
    networkList: computed(() => resources.networks.data || []),
    composeProjectList: computed(() => resources.composeProjects.data || []),
    loadImages,
    loadVolumes,
    loadNetworks,
    loadComposeProjects,
    saveContainerRemark,
    saveComposeProjectRemark,
    invalidate,
    invalidateAll
  }
})
