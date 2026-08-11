<script setup>
import { computed, onMounted, watch } from 'vue'
import SiteShell from './components/SiteShell.vue'
import { configureUnauthorizedHandler } from './lib/api.js'
import { applicationID, infrastructureStackID, navigate, route } from './state/router.js'
import { loadSession, session, setUser } from './state/session.js'
import ApplicationsView from './views/ApplicationsView.vue'
import ApplicationCreateView from './views/ApplicationCreateView.vue'
import ApplicationView from './views/ApplicationView.vue'
import LoginView from './views/LoginView.vue'
import RegisterView from './views/RegisterView.vue'
import ResetPasswordView from './views/ResetPasswordView.vue'
import NotFoundView from './views/NotFoundView.vue'
import PublicRootView from './views/PublicRootView.vue'
import InfrastructureView from './views/InfrastructureView.vue'
import StackView from './views/StackView.vue'

configureUnauthorizedHandler(()=>{setUser(null);navigate('/login',{replace:true})})
const id=computed(()=>applicationID(route.path))
const stackID=computed(()=>infrastructureStackID(route.path))
const publicRoot=computed(()=>route.path==='/')
const protectedPath=computed(()=>route.path==='/dashboard'||route.path==='/applications'||route.path==='/applications/new'||route.path==='/infrastructure'||Boolean(id.value)||Boolean(stackID.value))
const currentView=computed(()=>{
  if(publicRoot.value)return PublicRootView
  if(!session.loaded)return null
  if(protectedPath.value&&!session.authenticated){queueMicrotask(()=>navigate('/login',{replace:true}));return LoginView}
  if(route.path==='/register'&&!session.setupRequired&&!session.authenticated){queueMicrotask(()=>navigate('/login',{replace:true}));return LoginView}
  if(route.path==='/login'&&session.authenticated){queueMicrotask(()=>navigate('/dashboard',{replace:true}));return ApplicationsView}
  if(id.value)return ApplicationView
  if(stackID.value)return StackView
  switch(route.path){case '/dashboard':case '/applications':return ApplicationsView;case '/applications/new':return ApplicationCreateView;case '/infrastructure':return InfrastructureView;case '/login':return LoginView;case '/register':return RegisterView;case '/reset-password':return ResetPasswordView;default:return NotFoundView}
})
watch(()=>route.path,()=>{document.title=route.path==='/'?'microgarden':`${route.path.split('/').filter(Boolean).at(-1)||'microgarden'} — microgarden`},{immediate:true})
onMounted(loadSession)
</script>
<template>
  <component :is="currentView" v-if="publicRoot" />
  <SiteShell v-else><component :is="currentView" v-if="currentView" :id="stackID || id" :key="route.path"/></SiteShell>
</template>
