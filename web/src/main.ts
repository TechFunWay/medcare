import { createApp } from 'vue'
import { createPinia } from 'pinia'
import router from './router'
import App from './App.vue'
import { useThemeStore } from './stores/theme'
import { applyMedicineDict } from './utils/medicineMeta'
import './style.css'
import './styles/themes.css'
import './styles/auth.css'

const app = createApp(App)
app.use(createPinia())
useThemeStore().init()
app.use(router)
app.mount('#app')

// 启动时拉一次公开配置里的药品字典（剂型/规格/单位/包装规格），
// 让管理员在设置里维护的候选值在各页面下拉直接生效。
// 这里必须自己拼前缀：飞牛上应用挂在 /app/<包名>/ 网关前缀下，
// 裸 fetch('/api/...') 会打到网关根路径上（404），字典就悄悄退回内置默认值了。
// 拼法与 api/request.ts 里 axios 的处理保持一致：BASE_URL 为 '/' 时不加前缀。
const configBase = import.meta.env.BASE_URL === '/' ? '' : import.meta.env.BASE_URL.replace(/\/+$/, '')
fetch(configBase + '/api/configs/public')
  .then((r) => r.json())
  .then((j) => {
    const d = j?.data || {}
    applyMedicineDict({
      form: String(d.medcare_form_options || ''),
      spec: String(d.medcare_spec_options || ''),
      unit: String(d.medcare_unit_options || ''),
      packageSpec: String(d.medcare_package_spec_options || ''),
    })
  })
  .catch(() => { /* 拿不到就用内置默认值 */ })
