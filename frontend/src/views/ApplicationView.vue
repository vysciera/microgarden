<script setup>
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import { api } from '../lib/api.js'
import { navigate } from '../state/router.js'
import FlashMessage from '../components/FlashMessage.vue'
import FileDropInput from '../components/FileDropInput.vue'

const props = defineProps({ id: { type: String, required: true } })
const app = ref(null)
const domains = ref([])
const releases = ref([])
const configuration = ref([])
const deployments = ref([])
const storage = ref({ snapshots: [] })
const runtime = ref({ state: 'unknown' })
const logs = ref('')
const error = ref('')
const message = ref('')
const editing = ref(false)
const staticFile = ref(null)
const envFile = ref(null)
const configForm = reactive({ name: '', kind: 'variable', value: '' })
const cloneForm = reactive({ name: '', slug: '', primary_domain: '', copy_configuration: true, copy_active_release: true })
let timer = null

const form = reactive({ name: '', slug: '', description: '', runtime_type: 'static', visibility: 'public', primary_domain: '', persistent_path: '/data', health_path: '/', health_timeout_seconds: 30 })
const domainForm = reactive({ hostname: '', primary: false })
const releaseForm = reactive({ version: '', image_ref: '', digest: '', notes: '' })
const staticForm = reactive({ version: '', notes: '' })
const activeRelease = computed(() => releases.value.find((release) => release.active))
const runtimeState = computed(() => runtime.value?.state || 'unknown')

function populate() {
  if (!app.value) return
  Object.assign(form, {
    name: app.value.name,
    slug: app.value.slug,
    description: app.value.description || '',
    runtime_type: app.value.runtime_type,
    visibility: app.value.visibility,
    primary_domain: app.value.primary_domain || '',
    persistent_path: app.value.persistent_path || '/data',
    health_path: app.value.health_path ?? '/',
    health_timeout_seconds: app.value.health_timeout_seconds || 30,
  })
  if (!cloneForm.name) {
    cloneForm.name = `${app.value.name} copy`
    cloneForm.slug = `${app.value.slug}-copy`
  }
}

function showRuntimeError(data) {
  if (data?.runtime_error) message.value = `saved; runtime reconcile: ${data.runtime_error}`
}

async function load() {
  error.value = ''
  try {
    const data = await api(`/api/applications/${props.id}`)
    app.value = data.application
    domains.value = data.domains || []
    releases.value = data.releases || []
    configuration.value = data.configuration || []
    deployments.value = data.deployments || []
    storage.value = data.storage || { snapshots: [] }
    runtime.value = data.runtime || { state: 'unknown' }
    populate()
  } catch (caught) { error.value = caught.message }
}

async function refreshRuntime() {
  try {
    const [runtimeData, storageData, deploymentData] = await Promise.all([
      api(`/api/applications/${props.id}/runtime`),
      app.value?.runtime_type === 'container' ? api(`/api/applications/${props.id}/storage`).catch(() => null) : Promise.resolve(null),
      api(`/api/applications/${props.id}/deployments`).catch(() => null),
    ])
    runtime.value = runtimeData.runtime || { state: 'unknown' }
    if (storageData?.storage) storage.value = storageData.storage
    if (deploymentData?.deployments) deployments.value = deploymentData.deployments
  } catch (caught) { runtime.value = { state: 'unknown', error: caught.message } }
}

async function save() {
  try {
    const data = await api(`/api/applications/${props.id}`, { method: 'PUT', body: JSON.stringify(form) })
    app.value = data.application
    editing.value = false
    message.value = 'application updated'
    showRuntimeError(data)
    await load()
  } catch (caught) { error.value = caught.message }
}

async function setState(state) {
  try {
    const data = await api(`/api/applications/${props.id}/state`, { method: 'POST', body: JSON.stringify({ state }) })
    app.value = data.application
    message.value = `desired state set to ${state}`
    showRuntimeError(data)
    await load()
  } catch (caught) { error.value = caught.message }
}

async function restart() {
  try {
    const data = await api(`/api/applications/${props.id}/restart`, { method: 'POST' })
    runtime.value = data.runtime
    message.value = 'runtime restarted'
    await refreshRuntime()
  } catch (caught) { error.value = caught.message }
}

async function loadLogs() {
  try {
    const data = await api(`/api/applications/${props.id}/logs?tail=300`)
    logs.value = data.logs || '(no output)'
  } catch (caught) { error.value = caught.message }
}

async function addDomain() {
  try {
    const data = await api(`/api/applications/${props.id}/domains`, { method: 'POST', body: JSON.stringify(domainForm) })
    domainForm.hostname = ''; domainForm.primary = false
    showRuntimeError(data); await load()
  } catch (caught) { error.value = caught.message }
}

async function makePrimary(id) {
  try { const data = await api(`/api/applications/${props.id}/domains/${id}/primary`, { method: 'PUT' }); showRuntimeError(data); await load() }
  catch (caught) { error.value = caught.message }
}

async function removeDomain(id) {
  if (!confirm('Remove this domain alias?')) return
  try { const data = await api(`/api/applications/${props.id}/domains/${id}`, { method: 'DELETE' }); showRuntimeError(data); await load() }
  catch (caught) { error.value = caught.message }
}

async function saveConfiguration() {
  try {
    const data = await api(`/api/applications/${props.id}/configuration`, { method: 'POST', body: JSON.stringify(configForm) })
    Object.assign(configForm, { name: '', kind: 'variable', value: '' })
    message.value = 'runtime configuration updated'
    showRuntimeError(data); await load()
  } catch (caught) { error.value = caught.message }
}

async function replaceConfiguration(item) {
  const value = prompt(item.kind !== 'variable' ? `Replace secret ${item.name}` : `New value for ${item.name}`, item.kind !== 'variable' ? '' : item.value)
  if (value === null) return
  try {
    const data = await api(`/api/applications/${props.id}/configuration`, { method: 'POST', body: JSON.stringify({ name: item.name, kind: item.kind, value }) })
    message.value = `${item.name} updated`; showRuntimeError(data); await load()
  } catch (caught) { error.value = caught.message }
}

async function removeConfiguration(id) {
  if (!confirm('Remove this runtime configuration value?')) return
  try { const data = await api(`/api/applications/${props.id}/configuration/${id}`, { method: 'DELETE' }); message.value = 'runtime configuration removed'; showRuntimeError(data); await load() }
  catch (caught) { error.value = caught.message }
}

function chooseEnvFile(file) {
  error.value = ''
  if (!file) { envFile.value = null; return }
  if (file.size > 256 * 1024) {
    envFile.value = null
    error.value = '.env import is too large (maximum 256 KiB)'
    return
  }
  envFile.value = file
}
async function importEnv() {
  if (!envFile.value) { error.value = 'choose a .env file first'; return }
  try {
    const content = await envFile.value.text()
    const data = await api(`/api/applications/${props.id}/configuration/import`, { method: 'POST', body: JSON.stringify({ content, classify_secrets: true }) })
    envFile.value = null
    message.value = `imported ${data.imported} .env value${data.imported === 1 ? '' : 's'}`
    showRuntimeError(data); await load()
  } catch (caught) { error.value = caught.message }
}
function exportEnv() { window.location.assign(`/api/applications/${props.id}/configuration/export`) }

async function addContainerRelease() {
  try { await api(`/api/applications/${props.id}/releases`, { method: 'POST', body: JSON.stringify(releaseForm) }); Object.assign(releaseForm, { version: '', image_ref: '', digest: '', notes: '' }); await load() }
  catch (caught) { error.value = caught.message }
}
function chooseStaticFile(file) {
  error.value = ''
  if (!file) { staticFile.value = null; return }
  if (!file.name.toLowerCase().endsWith('.zip')) {
    staticFile.value = null
    error.value = 'static release must be a ZIP archive'
    return
  }
  if (file.size > 64 * 1024 * 1024) {
    staticFile.value = null
    error.value = 'static release archive is too large (maximum 64 MiB)'
    return
  }
  staticFile.value = file
}
async function uploadStaticRelease() {
  if (!staticFile.value) { error.value = 'choose a ZIP release first'; return }
  try {
    const body = new FormData(); body.append('version', staticForm.version); body.append('notes', staticForm.notes); body.append('file', staticFile.value)
    await api(`/api/applications/${props.id}/releases/static`, { method: 'POST', body })
    staticForm.version = ''; staticForm.notes = ''; staticFile.value = null; message.value = 'static release uploaded'; await load()
  } catch (caught) { error.value = caught.message }
}
async function activateRelease(id) {
  try { const data = await api(`/api/applications/${props.id}/releases/${id}/activate`, { method: 'PUT' }); message.value = 'active release updated'; showRuntimeError(data); await load() }
  catch (caught) { error.value = caught.message }
}
async function removeRelease(id) {
  if (!confirm('Delete this release? Static release files are also removed.')) return
  try { await api(`/api/applications/${props.id}/releases/${id}`, { method: 'DELETE' }); await load() }
  catch (caught) { error.value = caught.message }
}

async function createSnapshot() {
  try { const data = await api(`/api/applications/${props.id}/snapshots`, { method: 'POST' }); message.value = `snapshot ${data.snapshot.id} created`; await load() }
  catch (caught) { error.value = caught.message }
}
async function restoreSnapshot(id) {
  if (app.value.desired_state !== 'stopped') { error.value = 'stop the application before restoring a snapshot'; return }
  if (!confirm(`Restore snapshot ${id}? Current managed data will be replaced.`)) return
  try { await api(`/api/applications/${props.id}/snapshots/${id}/restore`, { method: 'POST' }); message.value = `snapshot ${id} restored`; await load() }
  catch (caught) { error.value = caught.message }
}
async function rollbackDeployment(item, restoreData) {
  const phrase = restoreData ? 'Roll back the release and restore its pre-deploy data snapshot?' : 'Roll back to the previous release without changing current data?'
  if (!confirm(phrase)) return
  try { const data = await api(`/api/applications/${props.id}/deployments/${item.id}/rollback`, { method: 'POST', body: JSON.stringify({ restore_data: restoreData }) }); message.value = data.message || 'deployment rolled back'; await load() }
  catch (caught) { error.value = caught.message }
}

async function cloneApplication() {
  if (!cloneForm.primary_domain) { error.value = 'clone requires a new primary domain'; return }
  try {
    const data = await api(`/api/applications/${props.id}/clone`, { method: 'POST', body: JSON.stringify(cloneForm) })
    navigate(`/applications/${data.application.id}`)
  } catch (caught) { error.value = caught.message }
}

async function removeApplication() {
  if (!confirm(`Delete ${app.value?.name}? The runtime container and network will be removed on reconciliation. Persistent application data is retained.`)) return
  try { await api(`/api/applications/${props.id}`, { method: 'DELETE' }); navigate('/dashboard') }
  catch (caught) { error.value = caught.message }
}

function bytes(value) {
  if (value === null || value === undefined) return '—'
  if (value === 0) return '0 B'
  if (value < 1024) return `${value} B`
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KB`
  const mb = value / (1024 * 1024)
  return mb >= 1024 ? `${(mb / 1024).toFixed(2)} GB` : `${mb.toFixed(1)} MB`
}
function uptime(startedAt) {
  if (!startedAt) return '—'
  const seconds = Math.max(0, Math.floor((Date.now() - new Date(startedAt).getTime()) / 1000))
  const days = Math.floor(seconds / 86400); const hours = Math.floor((seconds % 86400) / 3600); const minutes = Math.floor((seconds % 3600) / 60)
  return days ? `${days}d ${hours}h` : hours ? `${hours}h ${minutes}m` : `${minutes}m`
}
function short(value) { return value ? value.slice(0, 16) : '—' }

onMounted(async () => { await load(); timer = window.setInterval(refreshRuntime, 10000) })
onUnmounted(() => { if (timer) window.clearInterval(timer) })
</script>

<template>
  <section v-if="app" class="page">
    <header class="page-header application-title">
      <div><p class="eyebrow">application · {{ app.id }}</p><h1>{{ app.name }}</h1><a v-if="app.primary_domain" class="domain-link" :href="`https://${app.primary_domain}`" target="_blank" rel="noopener">{{ app.primary_domain }} ↗</a></div>
      <div class="header-actions">
        <button class="secondary" @click="editing = !editing">{{ editing ? 'close edit' : 'edit' }}</button>
        <button v-if="app.desired_state === 'running'" class="secondary" :disabled="runtimeState !== 'running'" @click="restart">restart</button>
        <button v-if="app.desired_state === 'stopped'" @click="setState('running')">start</button><button v-else class="danger" @click="setState('stopped')">stop</button>
      </div>
    </header>
    <FlashMessage :message="error" kind="error" /><FlashMessage :message="message" />

    <div class="runtime-banner">
      <div><span class="status-dot" :class="app.desired_state"></span><strong>desired {{ app.desired_state }}</strong></div>
      <div><span>observed runtime</span><strong>{{ runtimeState }}</strong></div>
      <div><span>health</span><strong>{{ runtime.health || 'unknown' }}</strong></div>
      <p v-if="runtime.error">{{ runtime.error }}</p><p v-else>release {{ runtime.release_id || '—' }} · container {{ runtime.container_id || '—' }}</p>
    </div>
    <section class="panel runtime-metrics">
      <div><span>uptime</span><strong>{{ uptime(runtime.started_at) }}</strong></div><div><span>memory</span><strong>{{ bytes(runtime.memory_bytes) }}</strong></div><div><span>cpu</span><strong>{{ runtime.cpu_percent == null ? '—' : `${runtime.cpu_percent.toFixed(2)}%` }}</strong></div><div><span>restarts</span><strong>{{ runtime.restart_count ?? '—' }}</strong></div><div class="runtime-metrics-action"><button class="secondary" @click="refreshRuntime">refresh</button></div>
    </section>

    <form v-if="editing" class="panel form-grid" @submit.prevent="save">
      <h2 class="full">application settings</h2>
      <label>name<input v-model="form.name" required></label><label>slug<input v-model="form.slug" required></label>
      <label class="full">primary domain<input v-model="form.primary_domain" required></label>
      <label>runtime<select v-model="form.runtime_type"><option value="static">static</option><option value="container">container</option></select></label>
      <label v-if="form.runtime_type === 'container'">persistent path<input v-model="form.persistent_path" placeholder="/data" required><small>Container path backed by this application's isolated Microgarden data directory.</small></label>
      <label>visibility<select v-model="form.visibility"><option value="public">public</option><option value="unlisted">unlisted</option><option value="private">private</option></select></label>
      <label>health path<input v-model="form.health_path" placeholder="/healthz"><small>2xx/3xx responses pass. Leave empty to disable HTTP health gating.</small></label>
      <label>health timeout<input v-model.number="form.health_timeout_seconds" type="number" min="2" max="120"><small>Seconds allowed for a deployment health gate.</small></label>
      <label class="full">description<textarea v-model="form.description" rows="5"></textarea></label><div class="form-actions full"><button>save changes</button></div>
    </form>

    <div class="detail-grid">
      <section class="panel">
        <div class="section-heading"><div><p class="eyebrow">releases</p><h2>{{ activeRelease?.version || 'no active release' }}</h2></div><span>{{ app.runtime_type }}</span></div>
        <form v-if="app.runtime_type === 'container'" class="stack-form" @submit.prevent="addContainerRelease">
          <label>version<input v-model="releaseForm.version" placeholder="v1.0.0" required></label><label>container image<input v-model="releaseForm.image_ref" placeholder="ghcr.io/example/project:v1.0.0" required><small>Private ghcr.io images use the runtime agent credential when configured.</small></label><label>digest<input v-model="releaseForm.digest" placeholder="sha256:… (recommended)"></label><label>notes<textarea v-model="releaseForm.notes" rows="3"></textarea></label><button>add container release</button>
        </form>
        <form v-else class="stack-form" @submit.prevent="uploadStaticRelease"><label>version<input v-model="staticForm.version" placeholder="v1.0.0" required></label><FileDropInput label="site ZIP" accept=".zip,application/zip" :selected-name="staticFile?.name || ''" hint="Drop a ZIP here or use the picker. index.html must be at the root of the ZIP." @select="chooseStaticFile" /><label>notes<textarea v-model="staticForm.notes" rows="3"></textarea></label><button>upload static release</button></form>
        <div class="record-list"><article v-for="release in releases" :key="release.id" class="record"><div><strong>{{ release.version }}</strong><small>{{ release.image_ref || release.kind }}</small><small>{{ new Date(release.created_at).toLocaleString() }}</small></div><div><span v-if="release.active" class="tag">active</span><button v-else class="text-button" @click="activateRelease(release.id)">activate</button><button v-if="!release.active" class="text-button danger-text" @click="removeRelease(release.id)">delete</button></div></article></div>
      </section>
      <section class="panel">
        <div class="section-heading"><div><p class="eyebrow">domains</p><h2>{{ app.primary_domain }}</h2></div><span>{{ domains.length }}</span></div>
        <form class="stack-form" @submit.prevent="addDomain"><label>hostname<input v-model="domainForm.hostname" placeholder="alias.neworigami.com" required></label><label class="check"><input v-model="domainForm.primary" type="checkbox"> make primary</label><button>add domain</button></form>
        <div class="record-list"><article v-for="domain in domains" :key="domain.id" class="record"><div><strong>{{ domain.hostname }}</strong><small>{{ domain.primary ? 'primary' : 'alias' }} · {{ domain.enabled ? 'enabled' : 'disabled' }}</small></div><div><span v-if="domain.primary" class="tag">primary</span><button v-else class="text-button" @click="makePrimary(domain.id)">make primary</button><button v-if="!domain.primary" class="text-button danger-text" @click="removeDomain(domain.id)">remove</button></div></article></div>
      </section>
    </div>

    <section v-if="app.runtime_type === 'container'" class="panel storage-panel">
      <div class="section-heading"><div><p class="eyebrow">storage</p><h2>persistent data</h2></div><button class="secondary" @click="createSnapshot">snapshot now</button></div>
      <div class="storage-summary storage-summary-four"><div><span>container path</span><strong>{{ app.persistent_path || '/data' }}</strong></div><div><span>host storage</span><strong>{{ storage.host_path || `applications/${app.id}/data` }}</strong></div><div><span>data size</span><strong>{{ bytes(storage.data_bytes) }}</strong></div><div><span>snapshots</span><strong>{{ storage.snapshots?.length || 0 }}/{{ storage.snapshot_retention || '—' }} · {{ bytes(storage.snapshot_bytes) }}</strong></div></div>
      <p class="muted config-note">Before a stateful replacement, Microgarden stops the old runtime, snapshots managed data, starts a candidate against that data, and waits for its health gate. If the candidate fails after startup, the pre-deploy snapshot is restored before the previous runtime is restarted; that failed candidate is then paused until you explicitly retry or change the release/configuration.</p>
      <div v-if="runtime.warnings?.length" class="storage-warnings"><p v-for="warning in runtime.warnings" :key="warning">{{ warning }}</p></div>
      <div class="record-list snapshot-list"><article v-for="snapshot in storage.snapshots || []" :key="snapshot.id" class="record"><div><strong>{{ snapshot.id }}</strong><small>{{ snapshot.reason }} · {{ new Date(snapshot.created_at).toLocaleString() }} · {{ bytes(snapshot.size_bytes) }}</small></div><div><button class="text-button" :disabled="app.desired_state !== 'stopped'" @click="restoreSnapshot(snapshot.id)">restore</button></div></article></div>
    </section>

    <section v-if="app.runtime_type === 'container'" class="panel configuration-panel">
      <div class="section-heading"><div><p class="eyebrow">configuration</p><h2>environment</h2></div><span>{{ configuration.length }}</span></div>
      <form class="config-form" @submit.prevent="saveConfiguration"><label>name<input v-model="configForm.name" placeholder="APP_ENV" required></label><label>kind<select v-model="configForm.kind"><option value="variable">variable</option><option value="secret">secret env</option><option value="secret_file">secret file</option></select></label><label class="config-value">value<input v-model="configForm.value" :type="configForm.kind === 'variable' ? 'text' : 'password'" required autocomplete="off"></label><button>save</button></form>
      <div class="env-tools"><FileDropInput label=".env import" :selected-name="envFile?.name || ''" hint="Drop hidden .env files directly from Finder; the picker remains available as a fallback." @select="chooseEnvFile" /><button class="secondary" @click="importEnv">import .env</button><button class="secondary" @click="exportEnv">export .env</button></div>
      <p class="muted config-note">Imports are literal: Microgarden does not evaluate shell expressions or interpolate variables. Secret-looking names are encrypted automatically; exports omit all secret values.</p>
      <div class="record-list"><article v-for="item in configuration" :key="item.id" class="record"><div><strong>{{ item.name }}</strong><small>{{ item.kind === 'variable' ? `${item.value} · variable` : item.kind === 'secret_file' ? '•••••••• · secret file' : '•••••••• · secret env' }}</small></div><div><button class="text-button" @click="replaceConfiguration(item)">{{ item.kind === 'variable' ? 'edit' : 'replace' }}</button><button class="text-button danger-text" @click="removeConfiguration(item.id)">remove</button></div></article></div>
    </section>

    <section class="panel deployment-panel">
      <div class="section-heading"><div><p class="eyebrow">history</p><h2>deployments</h2></div><span>{{ deployments.length }}</span></div>
      <div class="record-list"><article v-for="item in deployments" :key="item.id" class="record deployment-record"><div><strong>{{ item.action }} · {{ item.status }}</strong><small>{{ new Date(item.created_at).toLocaleString() }} · release {{ short(item.release_id) }}<template v-if="item.config_hash"> · config {{ short(item.config_hash) }}</template><template v-if="item.container_id"> · container {{ short(item.container_id) }}</template><template v-if="item.snapshot_id"> · snapshot {{ short(item.snapshot_id) }}</template></small><small v-if="item.previous_release_id && (item.previous_release_id !== item.release_id || item.previous_config_hash !== item.config_hash)">previous: release {{ short(item.previous_release_id) }}<template v-if="item.previous_config_hash"> · config {{ short(item.previous_config_hash) }}</template></small><small v-if="item.message">{{ item.message }}</small></div><div v-if="item.previous_release_id && item.previous_release_id !== item.release_id"><button class="text-button" @click="rollbackDeployment(item, false)">rollback release</button><button v-if="item.snapshot_id" class="text-button" @click="rollbackDeployment(item, true)">release + data</button></div></article></div>
    </section>

    <section class="panel logs-panel"><div class="section-heading"><div><p class="eyebrow">runtime</p><h2>container logs</h2></div><button class="secondary" @click="loadLogs">load latest</button></div><pre>{{ logs || 'Logs are loaded on demand.' }}</pre></section>

    <section class="panel clone-panel">
      <div class="section-heading"><div><p class="eyebrow">duplicate</p><h2>clone application</h2></div><span>new storage identity</span></div>
      <form class="form-grid" @submit.prevent="cloneApplication"><label>name<input v-model="cloneForm.name" required></label><label>slug<input v-model="cloneForm.slug" required></label><label class="full">primary domain<input v-model="cloneForm.primary_domain" placeholder="copy.neworigami.com" required></label><label class="check"><input v-model="cloneForm.copy_configuration" type="checkbox"> copy configuration and encrypted secrets</label><label class="check"><input v-model="cloneForm.copy_active_release" type="checkbox"> copy active release</label><p class="full muted config-note">Persistent data is never shared or copied by cloning. The clone receives its own application ID and empty managed data directory.</p><div class="form-actions full"><button class="secondary">clone application</button></div></form>
    </section>

    <section class="panel danger-zone"><div><p class="eyebrow">destructive</p><h2>delete application</h2><p class="muted">Removes Microgarden metadata, routes, runtime container, and application network. Persistent application data and retained snapshots remain on disk for operator recovery.</p></div><button class="danger" @click="removeApplication">delete application</button></section>
  </section>
  <section v-else class="page"><FlashMessage :message="error || 'loading…'" :kind="error ? 'error' : 'info'" /></section>
</template>
