<script setup>
import { reactive, ref } from 'vue'
import { api } from '../lib/api.js'
import { navigate } from '../state/router.js'
import { setUser } from '../state/session.js'
import FlashMessage from '../components/FlashMessage.vue'
const form = reactive({ username: '', password: '' })
const error = ref(''); const loading = ref(false)
async function submit() {
  error.value=''; loading.value=true
  try { const data=await api('/api/login',{method:'POST',body:JSON.stringify(form)}); setUser(data.user); navigate('/dashboard') }
  catch(caught){error.value=caught.message} finally{loading.value=false}
}
</script>
<template><section class="auth-page"><div class="auth-card"><p class="eyebrow">microgarden</p><h1>owner login</h1><p class="muted">Application infrastructure management.</p><FlashMessage :message="error" kind="error"/><form @submit.prevent="submit"><label>username<input v-model="form.username" autocomplete="username" required></label><label>password<input v-model="form.password" type="password" autocomplete="current-password" required></label><button :disabled="loading">{{ loading ? 'logging in…' : 'login' }}</button></form><button class="text-button subdued" @click="navigate('/reset-password')">reset password</button></div></section></template>
