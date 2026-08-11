<script setup>
import { onMounted, ref } from 'vue'
import { api } from '../lib/api.js'
import { navigate } from '../state/router.js'
import FlashMessage from '../components/FlashMessage.vue'
import FileDropInput from '../components/FileDropInput.vue'

const props = defineProps({ id: { type: String, required: true } })
const stack = ref(null)
const composeDraft = ref('')
const uploadName = ref('')
const logs = ref('')
const error = ref('')
const message = ref('')
const busy = ref(false)

async function load() {
  error.value = ''
  try {
    const data = await api(`/api/infrastructure/stacks/${encodeURIComponent(props.id)}`)
    stack.value = data.stack
    composeDraft.value = data.stack.compose || ''
  } catch (caught) { error.value = caught.message }
}

async function chooseCompose(file) {
  if (!file) return
  if (file.size > 2 * 1024 * 1024) { error.value = 'compose file is too large'; return }
  composeDraft.value = await file.text()
  uploadName.value = file.name
}

async function save() {
  busy.value = true
  try {
    const data = await api(`/api/infrastructure/stacks/${encodeURIComponent(props.id)}/compose`, { method: 'PUT', body: JSON.stringify({ content: composeDraft.value }) })
    stack.value = data.stack
    composeDraft.value = data.stack.compose || composeDraft.value
    uploadName.value = ''
    message.value = 'compose.yaml validated and saved; running containers are unchanged'
  } catch (caught) { error.value = caught.message }
  finally { busy.value = false }
}

async function action(name) {
  const destructive = name === 'stop'
  if (destructive && !confirm(`Stop stack ${props.id}?`)) return
  busy.value = true
  try {
    const data = await api(`/api/infrastructure/stacks/${encodeURIComponent(props.id)}/${name}`, { method: 'POST' })
    message.value = data.output?.trim() || `stack ${name} complete`
    await load()
  } catch (caught) { error.value = caught.message }
  finally { busy.value = false }
}

async function loadLogs() {
  try {
    const data = await api(`/api/infrastructure/stacks/${encodeURIComponent(props.id)}/logs?tail=400`)
    logs.value = data.logs || '(no output)'
  } catch (caught) { error.value = caught.message }
}

onMounted(load)
</script>

<template>
  <section class="page">
    <header class="page-header">
      <div>
        <p class="eyebrow">compose stack</p>
        <h1>{{ stack?.id || id }}</h1>
        <p class="muted">{{ stack?.path }}</p>
      </div>
      <div class="header-actions">
        <button class="secondary" @click="navigate('/infrastructure')">infrastructure</button>
        <button class="secondary" :disabled="busy" @click="action('restart')">restart</button>
        <button class="secondary" :disabled="busy" @click="action('stop')">stop</button>
        <button :disabled="busy" @click="action('apply')">apply</button>
      </div>
    </header>

    <FlashMessage :message="error" kind="error" />
    <FlashMessage :message="message" />

    <div v-if="stack" class="runtime-banner stack-runtime-banner">
      <div><span class="status-dot" :class="stack.running ? 'running' : 'stopped'"></span><strong>{{ stack.running ? 'running' : 'stopped' }}</strong></div>
      <div><small>services</small><strong>{{ stack.running }}/{{ stack.total }}</strong></div>
      <div><small>policy</small><strong>{{ stack.protected ? 'protected system stack' : 'managed stack' }}</strong></div>
      <p v-if="stack.error">{{ stack.error }}</p><p v-else>Compose changes are validated on save and applied only when you explicitly deploy them.</p>
    </div>

    <div class="detail-grid infrastructure-grid">
      <section class="panel">
        <div class="section-heading"><h2>compose.yaml</h2><span>validated draft</span></div>
        <FileDropInput label="replace from yaml" hint="selecting a file only replaces the editor draft" accept=".yaml,.yml,text/yaml,application/yaml" :selected-name="uploadName" @select="chooseCompose" />
        <label class="code-field">contents<textarea v-model="composeDraft" rows="34" spellcheck="false"></textarea></label>
        <div class="form-actions"><button class="secondary" :disabled="busy" @click="load">discard draft</button><button :disabled="busy" @click="save">validate + save</button></div>
      </section>

      <section class="panel logs-panel">
        <div class="section-heading"><h2>stack logs</h2><button class="secondary compact-button" @click="loadLogs">refresh</button></div>
        <pre>{{ logs || 'load logs to inspect the current stack output.' }}</pre>
      </section>
    </div>
  </section>
</template>
