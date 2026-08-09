<script setup>
import { reactive, ref } from 'vue'
import { api } from '../lib/api.js'
import { navigate } from '../state/router.js'
import { setUser } from '../state/session.js'
import FlashMessage from '../components/FlashMessage.vue'
const form=reactive({setup_token:'',username:'',password:'',password_confirmation:''})
const recovery=ref('');const saved=ref(false);const error=ref('');const loading=ref(false)
async function submit(){error.value='';loading.value=true;try{const data=await api('/api/register',{method:'POST',body:JSON.stringify(form)});setUser(data.user);recovery.value=data.recovery_key}catch(caught){error.value=caught.message}finally{loading.value=false}}
</script>
<template><section class="auth-page"><div v-if="!recovery" class="auth-card wide"><p class="eyebrow">first-run setup</p><h1>create owner</h1><p class="muted">Registration closes after this account is created.</p><FlashMessage :message="error" kind="error"/><form @submit.prevent="submit"><label>setup token<input v-model="form.setup_token" autocomplete="off" required></label><label>username<input v-model="form.username" autocomplete="username" required></label><label>password<input v-model="form.password" type="password" minlength="12" autocomplete="new-password" required></label><label>confirm password<input v-model="form.password_confirmation" type="password" minlength="12" autocomplete="new-password" required></label><small>At least 12 characters with letters and numbers.</small><button :disabled="loading">{{loading?'creating…':'create owner'}}</button></form></div><div v-else class="auth-card wide"><p class="eyebrow">recovery</p><h1>store this key</h1><p class="muted">It will not be shown again after you leave this screen.</p><output class="recovery-key">{{recovery}}</output><label class="check"><input v-model="saved" type="checkbox"> I stored the recovery key.</label><button :disabled="!saved" @click="navigate('/dashboard')">open microgarden</button></div></section></template>
