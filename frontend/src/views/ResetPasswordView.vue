<script setup>
import { reactive, ref } from 'vue'
import { api } from '../lib/api.js'
import { navigate } from '../state/router.js'
import FlashMessage from '../components/FlashMessage.vue'
const form=reactive({username:'',recovery_key:'',password:'',password_confirmation:''});const recovery=ref('');const error=ref('');const loading=ref(false)
async function submit(){error.value='';loading.value=true;try{const data=await api('/api/password-reset',{method:'POST',body:JSON.stringify(form)});recovery.value=data.recovery_key}catch(caught){error.value=caught.message}finally{loading.value=false}}
</script>
<template><section class="auth-page"><div class="auth-card wide"><template v-if="!recovery"><p class="eyebrow">recovery</p><h1>reset password</h1><FlashMessage :message="error" kind="error"/><form @submit.prevent="submit"><label>username<input v-model="form.username" required></label><label>recovery key<input v-model="form.recovery_key" required></label><label>new password<input v-model="form.password" type="password" minlength="12" required></label><label>confirm password<input v-model="form.password_confirmation" type="password" minlength="12" required></label><button :disabled="loading">{{loading?'resetting…':'reset password'}}</button></form></template><template v-else><h1>new recovery key</h1><p class="muted">The old recovery key is no longer valid.</p><output class="recovery-key">{{recovery}}</output><button @click="navigate('/login')">return to login</button></template></div></section></template>
